package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/config"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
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
