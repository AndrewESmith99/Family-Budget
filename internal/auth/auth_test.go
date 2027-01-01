package auth

import (
	"crypto/rand"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AndrewESmith99/Family-Budget/internal/database"
)

func fixture(t *testing.T) (*Service, string) {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "fixture.db")
	if err := database.Migrate(ctx, path); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	password := RandomToken()
	if err := CreateAdmin(ctx, db, "tester", password); err != nil {
		t.Fatal(err)
	}
	var key [32]byte
	rand.Read(key[:])
	return New(db, key), password
}

func TestPasswords(t *testing.T) {
	for _, bad := range []string{"", strings.Repeat(" ", 16), strings.Repeat("é", 14), strings.Repeat("x", 257)} {
		if _, err := hashPassword(bad); !errors.Is(err, ErrPassword) {
			t.Error("accepted invalid password")
		}
	}
	password := strings.Repeat("é", 15)
	a, err := hashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	b, err := hashPassword(password)
	if err != nil || a == b || !strings.HasPrefix(a, "$argon2id$") || strings.Contains(a, password) {
		t.Fatal("expected independent salted Argon2id hashes")
	}
	if !matches(a, password) || matches(a, password+"x") || matches(hashPrefix+"broken", password) ||
		matches(strings.Replace(a, "m=19456", "m=1", 1), password) {
		t.Fatal("incorrect password or hash validation")
	}
}

func TestSingleAdminAndSessionExpiry(t *testing.T) {
	s, password := fixture(t)
	ctx := t.Context()
	if err := CreateAdmin(ctx, s.db, "other", RandomToken()); err == nil {
		t.Fatal("replaced existing administrator")
	}
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	token, err := s.Login(ctx, "tester", password)
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := s.db.QueryRow("SELECT token_hash FROM sessions").Scan(&stored); err != nil || stored == token || stored == "" {
		t.Fatal("session digest missing or raw token stored")
	}
	if _, err := New(s.db, [32]byte{1}).User(ctx, token); !errors.Is(err, ErrSession) {
		t.Fatal("session accepted with a different key")
	}
	now = now.Add(SessionLifetime - time.Second)
	if name, err := s.User(ctx, token); name != "tester" || err != nil {
		t.Fatalf("session expired early: %v", err)
	}
	now = now.Add(time.Second)
	if _, err := s.User(ctx, token); !errors.Is(err, ErrSession) {
		t.Fatal("expired session accepted")
	}
	if err := s.ChangePassword(ctx, token, password, RandomToken()); !errors.Is(err, ErrSession) {
		t.Fatal("expired session changed password")
	}
}

func TestThrottleAndRecovery(t *testing.T) {
	s, password := fixture(t)
	ctx := t.Context()
	now := time.Now()
	s.now = func() time.Time { return now }
	for range 5 {
		if _, err := s.Login(ctx, "unknown", password); !errors.Is(err, ErrCredentials) {
			t.Fatal("expected login rejection")
		}
	}
	if _, err := s.Login(ctx, "tester", password); !errors.Is(err, ErrLimited) {
		t.Fatal("expected account-wide throttling")
	}
	now = now.Add(time.Minute)
	if _, err := s.Login(ctx, "tester", password); err != nil {
		t.Fatal(err)
	}
}

func TestSessionRevocationAndAudit(t *testing.T) {
	s, password := fixture(t)
	ctx := t.Context()
	token, err := s.Login(ctx, "tester", password)
	if err != nil {
		t.Fatal(err)
	}
	restarted := New(s.db, s.key)
	if _, err := restarted.User(ctx, token); err != nil {
		t.Fatal("active session lost on service restart")
	}
	if err := restarted.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Logout(ctx, token); !errors.Is(err, ErrSession) {
		t.Fatal("logged out an already revoked session")
	}
	token, err = restarted.Login(ctx, "tester", password)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.ChangePassword(ctx, token, password, RandomToken()); err != nil {
		t.Fatal(err)
	}
	var events string
	err = s.db.QueryRow(`SELECT group_concat(action, ',') FROM (
		SELECT action FROM audit_events WHERE entity_type='app_user' AND entity_id='1'
		AND user_id=1 AND before_json IS NULL AND after_json IS NULL AND reason IS NULL ORDER BY id
	)`).Scan(&events)
	if err != nil || events != "admin_created,login,logout,login,password_changed" {
		t.Fatal("expected one credential-free event for each successful account change")
	}
}

func TestPasswordChangeIsAtomic(t *testing.T) {
	s, password := fixture(t)
	ctx := t.Context()
	token, err := s.Login(ctx, "tester", password)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a failed audit write on this disposable database only.
	if _, err := s.db.Exec(`CREATE TEMP TRIGGER fail_audit BEFORE INSERT ON audit_events
		BEGIN SELECT RAISE(ABORT, 'simulated failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassword(ctx, token, password, RandomToken()); err == nil {
		t.Fatal("password change succeeded despite audit failure")
	}
	if _, err := s.User(ctx, token); err != nil {
		t.Fatalf("failed change revoked session: %v", err)
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_audit"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, "tester", password); err != nil {
		t.Fatalf("failed change replaced password: %v", err)
	}
}

func TestSessionChangesRequireAudit(t *testing.T) {
	s, password := fixture(t)
	ctx := t.Context()
	token, err := s.Login(ctx, "tester", password)
	if err != nil {
		t.Fatal(err)
	}
	// SQLite reports no execution error for a trigger that ignores an insert.
	if _, err := s.db.Exec(`CREATE TEMP TRIGGER skip_audit BEFORE INSERT ON audit_events
		BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if extra, err := s.Login(ctx, "tester", password); err == nil || extra != "" {
		t.Fatal("issued a session without an audit event")
	}
	if err := s.Logout(ctx, token); err == nil {
		t.Fatal("reported logout success without an audit event")
	}
	if _, err := s.User(ctx, token); err != nil {
		t.Fatalf("failed logout revoked the session: %v", err)
	}
	var sessions, events int
	err = s.db.QueryRow("SELECT count(*), (SELECT count(*) FROM audit_events) FROM sessions").Scan(&sessions, &events)
	if err != nil || sessions != 1 || events != 2 {
		t.Fatalf("expected original session and two events, got %d, %d, %v", sessions, events, err)
	}
}
