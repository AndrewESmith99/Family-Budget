// Package auth manages the single administrator and server-side sessions.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const SessionLifetime = 8 * time.Hour

var (
	ErrCredentials = errors.New("invalid username or password")
	ErrLimited     = errors.New("too many attempts, try again in a minute")
	ErrSession     = errors.New("session expired")
)

type Service struct {
	db       *sql.DB
	key      [32]byte
	now      func() time.Time
	mu       sync.Mutex
	failures []time.Time
}

func New(db *sql.DB, key [32]byte) *Service {
	return &Service{db: db, key: key, now: time.Now}
}

// CreateAdmin is only called by the local setup command. The single-user
// constraint prevents a second invocation from replacing the account.
func CreateAdmin(ctx context.Context, db *sql.DB, username, password string) error {
	if username == "" || len(username) > 128 || !utf8.ValidString(username) ||
		strings.TrimSpace(username) != username || strings.IndexFunc(username, unicode.IsControl) >= 0 {
		return errors.New("invalid administrator username")
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "INSERT INTO app_user(id, username, password_hash) VALUES(1, ?, ?)", username, hash)
	if err != nil {
		return errors.New("cannot create administrator, check whether setup is already complete")
	}
	return commit(ctx, tx, "admin_created")
}

// Keep the event in the same transaction. No credentials or tokens enter the audit log.
func commit(ctx context.Context, tx *sql.Tx, action string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events(user_id, action, entity_type, entity_id)
		VALUES(1, ?, 'app_user', '1')`, action)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Serialise expensive password checks for this single account. All usernames
// and client addresses share the same five-failure rolling window.
func (s *Service) authenticate(ctx context.Context, tx *sql.Tx, username, password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for len(s.failures) > 0 && !s.failures[0].After(now.Add(-time.Minute)) {
		s.failures = s.failures[1:]
	}
	if len(s.failures) >= 5 {
		return ErrLimited
	}
	var name, hash string
	err := tx.QueryRowContext(ctx, "SELECT username, password_hash FROM app_user WHERE id=1").Scan(&name, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !matches(hash, password) || name != username {
		s.failures = append(s.failures, now)
		return ErrCredentials
	}
	s.failures = nil
	return nil
}

func RandomToken() string {
	var token [32]byte
	rand.Read(token[:])
	return hex.EncodeToString(token[:])
}

func (s *Service) digest(purpose, token string) string {
	mac := hmac.New(sha256.New, s.key[:])
	mac.Write([]byte(purpose + ":" + token))
	return hex.EncodeToString(mac.Sum(nil))
}

// FormToken binds the form to a pre-login nonce or a specific session.
func (s *Service) FormToken(action, token string) string {
	return s.digest("form:"+action, token)
}

func (s *Service) Login(ctx context.Context, username, password string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if err := s.authenticate(ctx, tx, username, password); err != nil {
		return "", err
	}
	now := s.now().UTC()
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", now.Format(time.RFC3339)); err != nil {
		return "", err
	}
	token := RandomToken()
	_, err = tx.ExecContext(ctx, "INSERT INTO sessions(token_hash, user_id, expires_at) VALUES(?, 1, ?)",
		s.digest("session", token), now.Add(SessionLifetime).Format(time.RFC3339))
	if err != nil {
		return "", err
	}
	if err := commit(ctx, tx, "login"); err != nil {
		return "", err
	}
	return token, nil
}

type querier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) user(ctx context.Context, db querier, token string) (string, error) {
	if token == "" {
		return "", ErrSession
	}
	var name, expiry string
	err := db.QueryRowContext(ctx, `SELECT username, expires_at FROM sessions
		JOIN app_user ON app_user.id=sessions.user_id WHERE token_hash=?`, s.digest("session", token)).Scan(&name, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSession
	}
	if err != nil {
		return "", err
	}
	expires, err := time.Parse(time.RFC3339, expiry)
	if err != nil || !s.now().Before(expires) {
		return "", ErrSession
	}
	return name, nil
}

func (s *Service) User(ctx context.Context, token string) (string, error) {
	return s.user(ctx, s.db, token)
}

func (s *Service) Logout(ctx context.Context, token string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash=?", s.digest("session", token))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrSession
	}
	return commit(ctx, tx, "logout")
}

func (s *Service) ChangePassword(ctx context.Context, token, current, replacement string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	name, err := s.user(ctx, tx, token)
	if err != nil {
		return err
	}
	if err := s.authenticate(ctx, tx, name, current); err != nil {
		return err
	}
	if replacement == current {
		return ErrPassword
	}
	hash, err := hashPassword(replacement)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE app_user SET password_hash=? WHERE id=1", hash); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return err
	}
	return commit(ctx, tx, "password_changed")
}
