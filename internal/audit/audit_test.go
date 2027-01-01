package audit_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func fixture(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.sqlite3")
	if err := database.Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`INSERT INTO app_user VALUES(1,'fixture','unused');
		INSERT INTO financial_years VALUES(2027);
		INSERT INTO categories(id,kind,name) VALUES(1,'expense','Sample');
		INSERT INTO manual_actuals(id,entry_date,category_id,cents,description)
		VALUES(1,'2027-01-02',1,135000,'Synthetic entry')`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func checkState(t *testing.T, db *sql.DB, cents finance.Cents, events int) {
	t.Helper()
	var got finance.Cents
	var count int
	err := db.QueryRow(`SELECT cents, (SELECT count(*) FROM audit_events)
		FROM manual_actuals WHERE id=1`).Scan(&got, &count)
	if err != nil || got != cents || count != events {
		t.Fatalf("got %d cents, %d events, %v, want %d cents and %d events", got, count, err, cents, events)
	}
}

func edit(t *testing.T, db *sql.DB, next finance.Cents) error {
	t.Helper()
	ctx := t.Context()
	return audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		var old finance.Cents
		if err := tx.QueryRowContext(ctx, "SELECT cents FROM manual_actuals WHERE id=1").Scan(&old); err != nil {
			return audit.Event{}, err
		}
		_, err := tx.ExecContext(ctx, "UPDATE manual_actuals SET cents=? WHERE id=1", next)
		return audit.Event{
			Action: "edit", EntityType: "manual_actuals", EntityID: "1", Reason: "Corrected 'sample' amount",
			Before: audit.Fields{"cents": old}, After: audit.Fields{"cents": next},
		}, err
	})
}

func TestChangePreservesHistory(t *testing.T) {
	db := fixture(t)
	for i, next := range []finance.Cents{130000, 135000} {
		if err := edit(t, db, next); err != nil {
			t.Fatal(err)
		}
		checkState(t, db, next, i+1)
	}
	// Restoring a prior value must preserve the earlier event and its reason.
	var before, after int64
	var why, timestamp string
	err := db.QueryRow(`SELECT json_extract(before_json,'$.cents'), json_extract(after_json,'$.cents'),
		reason, occurred_at FROM audit_events WHERE user_id=1 AND action='edit'
		AND entity_type='manual_actuals' AND entity_id='1' ORDER BY id LIMIT 1`).
		Scan(&before, &after, &why, &timestamp)
	if err != nil || before != 135000 || after != 130000 || why != "Corrected 'sample' amount" {
		t.Fatalf("unexpected original event: %d, %d, %q, %v", before, after, why, err)
	}
	if _, err := time.Parse(time.DateTime, timestamp); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"UPDATE audit_events SET reason='rewritten' WHERE id=1",
		"DELETE FROM audit_events WHERE id=1",
		"INSERT OR REPLACE INTO audit_events(id,action,entity_type,entity_id) VALUES(1,'replace','test','1')",
	} {
		if _, err := db.Exec(statement); err == nil || !strings.Contains(err.Error(), "Audit append only") {
			t.Fatalf("expected append-only rejection for %s, got %v", statement, err)
		}
	}
	checkState(t, db, 135000, 2)
}

func TestCreatePreservesIntegerPrecisionAndNulls(t *testing.T) {
	db := fixture(t)
	ctx := t.Context()
	const amount finance.Cents = 9007199254740993
	err := audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		_, err := tx.ExecContext(ctx, `INSERT INTO manual_actuals(id,entry_date,category_id,cents,description)
			VALUES(2,'2027-12-31',1,?,'Fixture')`, amount)
		return audit.Event{Action: "create", EntityType: "manual_actuals", EntityID: "2",
			After: audit.Fields{"cents": amount, "category_id": 1, "entry_date": "2027-12-31", "deleted_at": nil}}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	var stored finance.Cents
	err = db.QueryRow(`SELECT json_extract(after_json,'$.cents') FROM audit_events
		WHERE before_json IS NULL AND reason IS NULL AND json_type(after_json,'$.deleted_at')='null'
		AND json_type(after_json,'$.cents')='integer'`).Scan(&stored)
	if err != nil || stored != amount {
		t.Fatalf("unexpected snapshot: %d, %v", stored, err)
	}
}

func TestEmptyAuditBatchRollsBack(t *testing.T) {
	db := fixture(t)
	err := audit.Changes(t.Context(), db, func(tx audit.Tx) ([]audit.Event, error) {
		_, err := tx.ExecContext(t.Context(), "UPDATE manual_actuals SET cents=130000 WHERE id=1")
		return nil, err
	})
	if !errors.Is(err, audit.ErrInvalidEvent) {
		t.Fatalf("expected rejection of empty audit batch, got %v", err)
	}
	checkState(t, db, 135000, 0)
}

func TestCallbackFailureRollsBack(t *testing.T) {
	db := fixture(t)
	stop := errors.New("reject change")
	err := audit.Change(t.Context(), db, func(tx audit.Tx) (audit.Event, error) {
		if _, err := tx.ExecContext(t.Context(), "UPDATE manual_actuals SET cents=130000 WHERE id=1"); err != nil {
			return audit.Event{}, err
		}
		return audit.Event{}, stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("expected callback error, got %v", err)
	}
	checkState(t, db, 135000, 0)
}

func TestMissingAuditRowRollsBack(t *testing.T) {
	for _, tc := range []struct{ name, trigger, want string }{
		{"insert error", "SELECT RAISE(ABORT, 'synthetic audit failure')", "synthetic audit failure"},
		{"skipped insert", "SELECT RAISE(IGNORE)", "expected one audit row"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := fixture(t)
			if _, err := db.Exec("CREATE TEMP TRIGGER reject_event BEFORE INSERT ON audit_events BEGIN " + tc.trigger + "; END"); err != nil {
				t.Fatal(err)
			}
			if err := edit(t, db, 130000); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
			checkState(t, db, 135000, 0)
		})
	}
}

func TestUnsafeOrIncompleteEventsFailClosed(t *testing.T) {
	db := fixture(t)
	ctx := t.Context()
	const sensitive = "synthetic-private-value"
	for _, event := range []audit.Event{
		{},
		{EntityType: "app_user", EntityID: "1", Action: "login", Reason: sensitive},
		{EntityType: "app_user", EntityID: "1", Action: "login", After: audit.Fields{"name": sensitive}},
		{EntityType: "app_user", EntityID: "1", Action: sensitive},
		{EntityType: "sessions", EntityID: sensitive, Action: "create"},
		{EntityType: "categories", EntityID: "1", Action: "edit", Before: audit.Fields{"password_hash": sensitive}},
		{EntityType: "categories", EntityID: "1", Action: "edit", After: audit.Fields{"token": sensitive}},
		{EntityType: "categories", EntityID: "1", Action: "edit", After: audit.Fields{"name": audit.Fields{"secret": sensitive}}},
		{EntityType: "manual_actuals", EntityID: "1", Action: "edit", Before: audit.Fields{"cents": 135000}, After: audit.Fields{"cents": 130000}, Reason: " "},
		{EntityType: "manual_actuals", EntityID: "1", Action: "create", After: audit.Fields{"cents": 12.34}},
		{EntityType: "manual_actuals", EntityID: "1", Action: "edit", After: audit.Fields{"cents": 130000}, Reason: "Missing old value"},
		{EntityType: "manual_actuals", EntityID: "1", Action: "delete", Before: audit.Fields{"cents": 130000}, Reason: "Missing new value"},
		{EntityType: "manual_actuals", EntityID: "1", Action: "restore", Before: audit.Fields{"deleted_at": "2027-01-02"}, After: audit.Fields{"deleted_at": nil}},
		{EntityType: "budget_versions", EntityID: "1", Action: "publish", After: audit.Fields{"status": "published"}},
		{EntityType: "financial_years", EntityID: "2027", Action: "create", After: audit.Fields{}},
		{EntityType: "financial_years", EntityID: "2027", Action: "create"},
	} {
		err := audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
			_, err := tx.ExecContext(ctx, "UPDATE manual_actuals SET cents=130000 WHERE id=1")
			return event, err
		})
		if !errors.Is(err, audit.ErrInvalidEvent) || strings.Contains(err.Error(), sensitive) {
			t.Fatal("unsafe event accepted or error disclosed sensitive data")
		}
		checkState(t, db, 135000, 0)
	}
}
