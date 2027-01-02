package migration

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/actuals"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
	"github.com/xuri/excelize/v2"
)

func importFixture(t *testing.T) (string, []byte, Preview) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "family-budget.sqlite3")
	if err := database.Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.ExecContext(t.Context(), `INSERT INTO app_user(id,username,password_hash) VALUES(1,'test','synthetic')`); err != nil {
		t.Fatal(err)
	}
	for _, item := range []categories.Category{{Name: "Power", Kind: finance.Expense}, {Name: "Pay", Kind: finance.Income}} {
		if err := categories.Save(t.Context(), db, item); err != nil {
			t.Fatal(err)
		}
	}
	items, err := categories.List(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	workbook := completeWorkbook(t)
	preview, err := Analyze(workbook, items, nil)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Unmapped != 0 || preview.Missing != 0 {
		t.Fatalf("fixture is not importable: %+v", preview)
	}
	return path, workbook, preview
}

func completeWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	if err := f.SetSheetName("Sheet1", "Budget 10"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Actual 10", "Variation 10", "Visa Worksheet", "Bank Worksheet"} {
		if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		num  int
		name string
	}{{2, "Power"}, {37, "Pay"}} {
		for _, sheet := range []string{"Budget 10", "Actual 10", "Variation 10"} {
			if err := f.SetCellValue(sheet, "A"+strconvI(row.num), row.name); err != nil {
				t.Fatal(err)
			}
		}
		for month := 2; month <= 13; month++ {
			cell := columnName(month) + strconvI(row.num)
			for _, sheet := range []string{"Budget 10", "Actual 10", "Variation 10"} {
				if err := f.SetCellValue(sheet, cell, 12.34); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := f.SetCellValue("Budget 10", "N"+strconvI(row.num), 148.08); err != nil {
			t.Fatal(err)
		}
		if err := f.SetCellValue("Actual 10", "N"+strconvI(row.num), 148.08); err != nil {
			t.Fatal(err)
		}
	}
	var data bytes.Buffer
	if err := f.Write(&data); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestCommitImportsAtomicallyAndPreventsDuplicate(t *testing.T) {
	path, workbook, preview := importFixture(t)
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dataDir := t.TempDir()
	result, err := Commit(t.Context(), db, dataDir, "synthetic.xlsx", workbook, preview, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.BudgetCells != 24 || result.ActualCells != 24 || result.VariationCells != 24 {
		t.Fatalf("unexpected imported cell counts: %+v", result)
	}
	info, err := os.Stat(result.StoredPath)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("source workbook is not protected: %v, %v", info, err)
	}
	var budget, actual, auditCount int
	if err := db.QueryRow("SELECT count(*) FROM budget_amounts").Scan(&budget); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM monthly_actual WHERE year=2010").Scan(&actual); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM audit_events").Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if budget != 24 || actual != 24 || auditCount < 75 {
		t.Fatalf("import totals/audit incomplete: budget=%d actual=%d audit=%d", budget, actual, auditCount)
	}
	if _, err := Commit(t.Context(), db, dataDir, "again.xlsx", workbook, preview, true); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate import returned %v", err)
	}
	var runs int
	if err := db.QueryRow("SELECT count(*) FROM migration_runs").Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("duplicate created migration run count=%d err=%v", runs, err)
	}
}

func TestCommitDatabaseRollbackKeepsRetryableProtectedSource(t *testing.T) {
	path, workbook, preview := importFixture(t)
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), `CREATE TRIGGER test_fail_import BEFORE INSERT ON historical_actuals
		BEGIN SELECT RAISE(ABORT,'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	var auditBefore int
	if err := db.QueryRow("SELECT count(*) FROM audit_events").Scan(&auditBefore); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if _, err := Commit(t.Context(), db, dataDir, "synthetic.xlsx", workbook, preview, true); err == nil {
		t.Fatal("expected synthetic transaction failure")
	}
	for _, table := range []string{"migration_runs", "budget_versions", "budget_amounts", "historical_actuals", "actual_source", "audit_events"} {
		var count int
		if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil || table != "audit_events" && count != 0 || table == "audit_events" && count != auditBefore {
			t.Fatalf("rollback changed rows in %s to %d (before %d, err %v)", table, count, auditBefore, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dataDir, "migration-sources"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("source was not retained for safe retry: %v, %v", entries, err)
	}
	if _, err := db.ExecContext(context.Background(), "DROP TRIGGER test_fail_import"); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(t.Context(), db, dataDir, "synthetic.xlsx", workbook, preview, true); err != nil {
		t.Fatalf("retry after rollback failed: %v", err)
	}
}

func TestCommitRequiresCompleteValuesAndAcknowledgedWarnings(t *testing.T) {
	path, workbook, preview := importFixture(t)
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	preview.Issues = []Issue{{Kind: "variation-mismatch", Sheet: "Variation 10", Cell: "B2", Message: "synthetic discrepancy"}}
	if _, err := Commit(t.Context(), db, t.TempDir(), "synthetic.xlsx", workbook, preview, false); !errors.Is(err, ErrReview) {
		t.Fatalf("unreviewed warning returned %v", err)
	}
	preview.Rows[0].Budget[0].Present = false
	if _, err := Commit(t.Context(), db, t.TempDir(), "synthetic.xlsx", workbook, preview, true); !errors.Is(err, ErrImport) {
		t.Fatalf("missing budget value returned %v", err)
	}
}

func TestCommitRejectsManualOverlapWithoutChangingExistingActuals(t *testing.T) {
	path, workbook, preview := importFixture(t)
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), "INSERT INTO financial_years(year) VALUES(2010)"); err != nil {
		t.Fatal(err)
	}
	if _, err := actuals.Create(t.Context(), db, actuals.Cell{Year: 2010, Month: 1, CategoryID: 1}, "02/01/2010", 700, "Existing", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(t.Context(), db, t.TempDir(), "synthetic.xlsx", workbook, preview, true); !errors.Is(err, ErrOverlap) {
		t.Fatalf("manual overlap returned %v", err)
	}
	var historical, runs int
	if err := db.QueryRow("SELECT count(*) FROM historical_actuals").Scan(&historical); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM migration_runs").Scan(&runs); err != nil {
		t.Fatal(err)
	}
	total, err := actuals.Total(t.Context(), db, actuals.Cell{Year: 2010, Month: 1, CategoryID: 1})
	if err != nil || historical != 0 || runs != 0 || total != 700 {
		t.Fatalf("overlap changed source: historical=%d runs=%d total=%d err=%v", historical, runs, total, err)
	}
}

func strconvI(value int) string { return strconv.Itoa(value) }

func columnName(column int) string {
	return string(rune('A' + column - 1))
}
