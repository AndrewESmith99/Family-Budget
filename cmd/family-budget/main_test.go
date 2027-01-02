package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/config"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/envlock"
)

func TestCheckConfig(t *testing.T) {
	for _, env := range []string{"TEST", "LIVE"} {
		t.Setenv("FAMILY_BUDGET_ENV", env)
		var out strings.Builder
		if err := run([]string{"check-config"}, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out.String(), "Family Budget "+env+"\n") {
			t.Errorf("expected %s identification, got %q", env, out.String())
		}
	}
}

func TestMigrateUsesOnlyTestDirectory(t *testing.T) {
	test := config.Config{Environment: "TEST", DataDir: t.TempDir()}
	live := config.Config{Environment: "LIVE", DataDir: t.TempDir()}
	if err := migrate(t.Context(), live, io.Discard); err == nil {
		t.Fatal("accepted a migration for a disposable LIVE profile")
	}
	link := filepath.Join(t.TempDir(), "redirect")
	if err := os.Symlink(live.DataDir, link); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), config.Config{Environment: "TEST", DataDir: link}, io.Discard); err == nil {
		t.Fatal("accepted a redirected TEST directory")
	}
	if err := migrate(t.Context(), test, io.Discard); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), filepath.Join(test.DataDir, "family-budget.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if entries, err := os.ReadDir(live.DataDir); err != nil || len(entries) != 0 {
		t.Fatalf("expected untouched disposable LIVE directory, got %v, %v", entries, err)
	}
}

func TestLiveMigrationRequiresSeparateCommandAndConfirmation(t *testing.T) {
	dir := t.TempDir()
	var out strings.Builder
	if err := migrate(context.Background(), config.Config{Environment: "LIVE", DataDir: dir}, &out); err == nil {
		t.Fatal("ordinary migrate accepted LIVE")
	}
	if err := migrateLive(context.Background(), config.Config{Environment: "TEST", DataDir: dir}, &out); err == nil {
		t.Fatal("LIVE migrate command accepted TEST")
	}
	if err := migrateLive(t.Context(), config.Config{Environment: "LIVE", DataDir: dir}, &out); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), filepath.Join(dir, "family-budget.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version != 2 {
		t.Fatalf("disposable LIVE-configured database version %d: %v", version, err)
	}
	db.Close()
}

func TestTestResetIsConfirmedLoggedAndDoesNotTouchLiveConfiguredDatabase(t *testing.T) {
	testDir := t.TempDir()
	testPath := filepath.Join(testDir, "family-budget.sqlite3")
	if err := database.Migrate(t.Context(), testPath); err != nil {
		t.Fatal(err)
	}
	testDB, err := database.Open(t.Context(), testPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testDB.Exec("INSERT INTO financial_years VALUES(2027)"); err != nil {
		t.Fatal(err)
	}
	if err := testDB.Close(); err != nil {
		t.Fatal(err)
	}
	sources := filepath.Join(testDir, "migration-sources")
	if err := os.Mkdir(sources, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sources, "synthetic.xlsx"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	test := config.Config{Environment: "TEST", DataDir: testDir}
	var out strings.Builder
	if err := resetTest(t.Context(), test, &out); err != nil {
		t.Fatal(err)
	}
	clean, err := database.Open(t.Context(), testPath)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := clean.QueryRow("SELECT count(*) FROM financial_years").Scan(&count); err != nil || count != 0 {
		t.Fatalf("reset left financial years: %d %v", count, err)
	}
	if err := clean.QueryRow("SELECT count(*) FROM app_user").Scan(&count); err != nil || count != 0 {
		t.Fatalf("reset left administrator: %d %v", count, err)
	}
	clean.Close()
	if _, err := os.Stat(sources); !os.IsNotExist(err) {
		t.Fatalf("TEST source files remain after reset: %v", err)
	}
	logPath := filepath.Join(testDir, "test-operations.log")
	log, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(log), "TEST reset started") || !strings.Contains(string(log), "TEST reset completed") {
		t.Fatalf("reset outcome was not recorded: %q, %v", log, err)
	}
	info, err := os.Stat(logPath)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("operations log is not private: %v, %v", info, err)
	}

	liveDir := t.TempDir()
	livePath := filepath.Join(liveDir, "family-budget.sqlite3")
	if err := database.Migrate(t.Context(), livePath); err != nil {
		t.Fatal(err)
	}
	liveDB, err := database.Open(t.Context(), livePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := liveDB.Exec("INSERT INTO financial_years VALUES(2028)"); err != nil {
		t.Fatal(err)
	}
	if err := liveDB.Close(); err != nil {
		t.Fatal(err)
	}
	if err := resetTest(t.Context(), config.Config{Environment: "LIVE", DataDir: liveDir}, &out); err == nil {
		t.Fatal("reset accepted LIVE")
	}
	liveDB, err = database.Open(t.Context(), livePath)
	if err != nil {
		t.Fatal(err)
	}
	var liveYear int
	if err := liveDB.QueryRow("SELECT year FROM financial_years").Scan(&liveYear); err != nil || liveYear != 2028 {
		t.Fatalf("reset changed live configured database: year=%d err=%v", liveYear, err)
	}
	liveDB.Close()
}

func TestResetRefusesWhileServeLockIsHeld(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "family-budget.sqlite3")
	if err := database.Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	serveLock, err := envlock.Acquire(filepath.Join(dir, "family-budget.lock"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer serveLock.Close()
	if err := resetTest(t.Context(), config.Config{Environment: "TEST", DataDir: dir}, io.Discard); !errors.Is(err, envlock.ErrBusy) {
		t.Fatalf("reset with active server lock returned %v", err)
	}
	log, err := os.ReadFile(filepath.Join(dir, "test-operations.log"))
	if err != nil || !strings.Contains(string(log), "refused-active-service") {
		t.Fatalf("blocked reset outcome was not logged: %q, %v", log, err)
	}
	opened, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("active TEST database was changed: %v", err)
	}
	opened.Close()
}

func TestStartupRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		env  string
		args []string
	}{
		{"", []string{"check-config"}},
		{"unknown", []string{"check-config"}},
		{"TEST", nil},
		{"TEST", []string{"unknown"}},
		{"TEST", []string{"create-admin"}},
		{"TEST", []string{"create-admin", "test", "unexpected-argument"}},
		{"TEST", []string{"check-config", "LIVE"}},
		{"TEST", []string{"test-reset"}},
		{"TEST", []string{"test-reset", "--confirm", "LIVE"}},
		{"LIVE", []string{"test-sample", "--confirm", "TEST"}},
		{"LIVE", []string{"test-reset", "--confirm", "TEST"}},
		{"TEST", []string{"migrate-live"}},
		{"LIVE", []string{"migrate-live"}},
		{"LIVE", []string{"migrate-live", "--confirm", "TEST"}},
	} {
		t.Setenv("FAMILY_BUDGET_ENV", tc.env)
		var out strings.Builder
		if err := run(tc.args, &out); err == nil || out.Len() != 0 {
			t.Errorf("env %q, args %q: got %q, %v, want no output and error", tc.env, tc.args, out.String(), err)
		}
	}
}

func TestSetupRejectsNonTerminalInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	w.Close()
	if _, err := readPassword(io.Discard, int(r.Fd())); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("expected interactive terminal requirement, got %v", err)
	}
}
