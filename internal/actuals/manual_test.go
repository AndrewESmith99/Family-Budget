package actuals_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/actuals"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func fixture(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "actuals.db")
	if err := database.Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("INSERT INTO app_user VALUES(1,'fixture','unused'); INSERT INTO financial_years VALUES(2027)"); err != nil {
		t.Fatal(err)
	}
	if err := categories.Save(t.Context(), db, categories.Category{Name: "Home", Kind: finance.Expense}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestManualActualLifecycle(t *testing.T) {
	ctx := t.Context()
	db := fixture(t)
	cell := actuals.Cell{Year: 2027, Month: 1, CategoryID: 1}
	if _, err := actuals.Create(ctx, db, cell, "01/01/2027", 0, "Invalid", ""); !errors.Is(err, actuals.ErrEntry) {
		t.Fatal(err)
	}
	if _, err := actuals.Create(ctx, db, cell, "31/02/2027", 100, "Invalid date", ""); !errors.Is(err, actuals.ErrEntry) {
		t.Fatal(err)
	}
	id, err := actuals.Create(ctx, db, cell, "02/01/2027", 12345, "Electricity", "")
	if err != nil {
		t.Fatal(err)
	}
	total, err := actuals.Total(ctx, db, cell)
	if err != nil || total != 12345 {
		t.Fatalf("total %d: %v", total, err)
	}
	if err := actuals.Edit(ctx, db, id, "03/01/2027", -500, "Refund", "Returned item"); err != nil {
		t.Fatal(err)
	}
	total, err = actuals.Total(ctx, db, cell)
	if err != nil || total != -500 {
		t.Fatalf("refund total %d: %v", total, err)
	}
	if err := actuals.Delete(ctx, db, id, "Duplicate entry"); err != nil {
		t.Fatal(err)
	}
	total, _ = actuals.Total(ctx, db, cell)
	if total != 0 {
		t.Fatal(total)
	}
	if err := actuals.Restore(ctx, db, id, "Restore entry"); err != nil {
		t.Fatal(err)
	}
	total, _ = actuals.Total(ctx, db, cell)
	if total != -500 {
		t.Fatal(total)
	}
	if err := actuals.Delete(ctx, db, id, "Again"); err != nil {
		t.Fatal(err)
	}
	var events int
	if err := db.QueryRow("SELECT count(*) FROM audit_events WHERE entity_type='manual_actuals'").Scan(&events); err != nil || events != 5 {
		t.Fatalf("events %d %v", events, err)
	}
	if _, err := db.Exec("DELETE FROM manual_actuals WHERE id=?", id); err == nil {
		t.Fatal("hard deletion accepted")
	}
}

func TestHistoricalCellBlocksManualChanges(t *testing.T) {
	ctx := t.Context()
	db := fixture(t)
	cell := actuals.Cell{Year: 2027, Month: 1, CategoryID: 1}
	if _, err := db.Exec("INSERT INTO migration_runs VALUES(1,'synthetic.xlsx',lower(hex(zeroblob(32))),'committed',NULL,CURRENT_TIMESTAMP); INSERT INTO historical_actuals VALUES(2027,1,1,10000,1,'Actual','B2'); INSERT INTO actual_source VALUES(2027,1,1,'historical')"); err != nil {
		t.Fatal(err)
	}
	if _, err := actuals.Create(ctx, db, cell, "02/01/2027", 100, "Blocked", ""); !errors.Is(err, actuals.ErrHistorical) {
		t.Fatal(err)
	}
	total, err := actuals.Total(ctx, db, cell)
	if err != nil || total != 10000 {
		t.Fatalf("%d %v", total, err)
	}
}

func TestHistoricalSourceSwitchRequiresFreshPreviewAndKeepsEvidence(t *testing.T) {
	ctx := t.Context()
	db := fixture(t)
	cell := actuals.Cell{Year: 2027, Month: 1, CategoryID: 1}
	if _, err := db.Exec("INSERT INTO migration_runs VALUES(1,'synthetic.xlsx',lower(hex(zeroblob(32))),'committed',NULL,CURRENT_TIMESTAMP); INSERT INTO historical_actuals VALUES(2027,1,1,15000,1,'Actual','B2'); INSERT INTO actual_source VALUES(2027,1,1,'historical')"); err != nil {
		t.Fatal(err)
	}
	preview, err := actuals.PreviewManualSwitch(ctx, db, cell)
	if err != nil || preview.Historical != 15000 || preview.Manual != 0 {
		t.Fatalf("switch preview %+v: %v", preview, err)
	}
	if err := actuals.SwitchToManual(ctx, db, cell, actuals.SourcePreview{Historical: 14999}, "Switch after review"); !errors.Is(err, actuals.ErrHistorical) {
		t.Fatalf("stale source preview returned %v", err)
	}
	if err := actuals.SwitchToManual(ctx, db, cell, preview, "Switch after review"); err != nil {
		t.Fatal(err)
	}
	total, err := actuals.Total(ctx, db, cell)
	if err != nil || total != 0 {
		t.Fatalf("manual mode did not replace historical amount: %d %v", total, err)
	}
	if _, err := actuals.Create(ctx, db, cell, "10/01/2027", 12000, "Replacement", ""); err != nil {
		t.Fatal(err)
	}
	total, err = actuals.Total(ctx, db, cell)
	if err != nil || total != 12000 {
		t.Fatalf("manual replacement amount counted incorrectly: %d %v", total, err)
	}
	var historical int
	if err := db.QueryRow("SELECT cents FROM historical_actuals WHERE year=2027 AND month=1 AND category_id=1").Scan(&historical); err != nil || historical != 15000 {
		t.Fatalf("historical evidence changed: %d %v", historical, err)
	}
}
