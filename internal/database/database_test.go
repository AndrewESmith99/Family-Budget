package database

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/migrations"
	"github.com/mattn/go-sqlite3"
)

func newDatabase(t *testing.T) (string, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "budget ?#1.sqlite3")
	if err := Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	return path, openDatabase(t, path)
}

func openDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func execSQL(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}

func checkInt(t *testing.T, db *sql.DB, query string, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(t.Context(), query).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("%s returned %d, want %d", query, got, want)
	}
}

func TestMigrateAndReopen(t *testing.T) {
	path, db := newDatabase(t)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("unexpected database permissions %o", info.Mode().Perm())
	}
	checkInt(t, db, "SELECT count(*) FROM pragma_table_list WHERE strict = 1", 14)
	checkInt(t, db, "SELECT count(*) FROM sqlite_schema WHERE type = 'trigger'", 16)
	checkInt(t, db, "SELECT count(*) FROM sqlite_schema WHERE type = 'view'", 2)
	checkInt(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
	checkInt(t, db, "SELECT integrity_check = 'ok' FROM pragma_integrity_check", 1)
	execSQL(t, db, `INSERT INTO financial_years VALUES(2027);
		INSERT INTO categories(id,kind,name) VALUES(1,'expense','Sample');
		INSERT INTO manual_actuals(entry_date,category_id,cents,description)
		VALUES('2027-01-01',1,12000,'Synthetic purchase')`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db = openDatabase(t, path)
	checkInt(t, db, "SELECT count(*) FROM schema_migrations", 2)
	checkInt(t, db, "SELECT max(version) FROM schema_migrations", 2)
	checkInt(t, db, "SELECT cents FROM monthly_actual WHERE year=2027 AND month=1", 12000)
}

func TestMigration002UpgradesV1WithoutChangingExistingRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.sqlite3")
	db, err := sql.Open(driverName, "file:"+path+"?_foreign_keys=on&_recursive_triggers=on")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(migrations.Scripts()[0]); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, `INSERT INTO financial_years VALUES(2027);
		INSERT INTO categories(id,kind,name) VALUES(1,'expense','Synthetic');
		INSERT INTO manual_actuals(entry_date,category_id,cents,description)
		VALUES('2027-02-03',1,456,'Preserved test row')`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db = openDatabase(t, path)
	checkInt(t, db, "SELECT max(version) FROM schema_migrations", 2)
	checkInt(t, db, "SELECT count(*) FROM manual_actuals WHERE cents=456", 1)
	checkInt(t, db, "SELECT count(*) FROM sqlite_schema WHERE name='historical_actuals_no_update'", 1)
}

func TestSQLiteCLICompatibility(t *testing.T) {
	sqlite, err := exec.LookPath("sqlite3")
	if errors.Is(err, exec.ErrNotFound) {
		t.Skip("SQLite CLI unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cli.sqlite3")
	cmd := exec.CommandContext(t.Context(), sqlite, "-init", os.DevNull, "-batch", "-bail", path)
	cmd.Stdin = strings.NewReader(migrations.Scripts()[0] + "\nINSERT INTO financial_years VALUES(2027);")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create database with SQLite CLI: %v, %s", err, output)
	}
	if err := Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	checkInt(t, openDatabase(t, path), "SELECT year FROM financial_years", 2027)
}

func TestRejectUnrecognisedMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "other.sqlite3")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	execSQL(t, db, "PRAGMA application_id=12345")
	if err := Migrate(t.Context(), path); err == nil {
		t.Fatal("initialised another application's empty database")
	}
	checkInt(t, db, "SELECT count(*) FROM sqlite_schema", 0)
	checkInt(t, db, "PRAGMA application_id", 12345)
}

func TestConnectionGuardsSurvivePoolReplacement(t *testing.T) {
	_, db := newDatabase(t)
	if db.Stats().MaxOpenConnections != 1 {
		t.Fatal("expected a single open connection")
	}
	// Discard every idle connection to exercise the driver on each open.
	db.SetMaxIdleConns(0)
	checkInt(t, db, "PRAGMA foreign_keys", 1)
	checkInt(t, db, "PRAGMA recursive_triggers", 1)
	execSQL(t, db, `INSERT INTO audit_events(id,action,entity_type,entity_id)
		VALUES(1,'create','fixture','1')`)
	for _, query := range []string{
		"INSERT INTO categories(parent_id,kind,name) VALUES(999,'expense','Orphan')",
		"INSERT INTO financial_years VALUES(1800)",
		"INSERT INTO app_settings VALUES('test','invalid JSON')",
		"INSERT OR REPLACE INTO audit_events(id,action,entity_type,entity_id) VALUES(1,'replace','fixture','1')",
	} {
		_, err := db.ExecContext(t.Context(), query)
		var sqliteErr sqlite3.Error
		if !errors.As(err, &sqliteErr) || sqliteErr.Code != sqlite3.ErrConstraint {
			t.Errorf("expected constraint failure for %s, got %v", query, err)
		}
	}
	checkInt(t, db, "SELECT count(*) FROM audit_events WHERE action='create'", 1)
}

func TestMigrationFailureRollsBackAndStops(t *testing.T) {
	path, db := newDatabase(t)
	execSQL(t, db, "INSERT INTO financial_years VALUES(2027)")
	// Synthetic scripts exercise the runner without changing the approved SQL.
	scripts := append(migrations.Scripts(),
		`BEGIN IMMEDIATE;
		 CREATE TABLE scratch(id INTEGER PRIMARY KEY);
		 INSERT INTO financial_years VALUES(2028);
			 INSERT INTO schema_migrations(version) VALUES(3);
		 INSERT INTO financial_years VALUES(2027);
		 COMMIT;`,
		"INSERT INTO financial_years VALUES(2029);")
	err := checkSchema(t.Context(), db, scripts, true)
	if err == nil || !strings.Contains(err.Error(), "migration 003") {
		t.Fatalf("expected failure in third script, got %v", err)
	}
	checkInt(t, db, "SELECT count(*) FROM sqlite_schema WHERE name='scratch'", 0)
	checkInt(t, db, "SELECT count(*) FROM financial_years", 1)
	checkInt(t, db, "SELECT max(version) FROM schema_migrations", 2)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	checkInt(t, openDatabase(t, path), "SELECT year FROM financial_years", 2027)
}

func TestRejectInvalidSchema(t *testing.T) {
	for _, tc := range []struct{ name, change, reason string }{
		{"newer", "INSERT INTO schema_migrations(version) VALUES(3)", "newer"},
		{"gap", "DELETE FROM schema_migrations WHERE version=1", "non-sequential"},
		{"empty history", "DELETE FROM schema_migrations", "missing"},
		{"unversioned", "DROP TABLE schema_migrations", "unrecognised"},
		{"lost trigger", "DROP TRIGGER audit_no_delete", "differs"},
		{"lost table", "DROP TABLE historical_variations", "differs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, db := newDatabase(t)
			execSQL(t, db, "INSERT INTO financial_years VALUES(2027)")
			execSQL(t, db, tc.change)
			if err := Migrate(t.Context(), path); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("expected %q migration error, got %v", tc.reason, err)
			}
			if opened, err := Open(t.Context(), path); err == nil {
				opened.Close()
				t.Fatal("opened an invalid database")
			}
			checkInt(t, db, "SELECT year FROM financial_years", 2027)
		})
	}
}

func TestOpenNeverInitialisesAndMigrateRefusesUnsafeFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "budget.sqlite3")
	if db, err := Open(t.Context(), path); err == nil {
		db.Close()
		t.Fatal("opened missing path")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no file, got %v", err)
	}
	if err := os.WriteFile(path, []byte("unrelated file"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "linked.sqlite3")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{path, link, dir} {
		if err := Migrate(t.Context(), target); err == nil {
			t.Errorf("unexpected migration success on %s", target)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "unrelated file" {
		t.Fatalf("unexpected file contents %q, error %v", data, err)
	}
}
