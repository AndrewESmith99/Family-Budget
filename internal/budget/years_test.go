package budget_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func fixture(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "years.db")
	if err := database.Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("INSERT INTO app_user VALUES(1,'fixture','unused')"); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestCalendarYears(t *testing.T) {
	db := fixture(t)
	ctx := t.Context()
	for _, year := range []int{1899, 2201} {
		if err := budget.CreateYear(ctx, db, year, false); !errors.Is(err, budget.ErrYear) {
			t.Errorf("accepted year %d: %v", year, err)
		}
	}
	for _, year := range []int{2027, 1900, 2200} {
		if err := budget.CreateYear(ctx, db, year, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := budget.CreateYear(ctx, db, 2027, true); !errors.Is(err, budget.ErrDuplicateYear) {
		t.Fatalf("duplicate year: %v", err)
	}
	years, err := budget.Years(ctx, db)
	if err != nil || !slices.Equal(years, []int{2200, 2027, 1900}) {
		t.Fatalf("years: %v, %v", years, err)
	}
	var drafts, amounts, cats, events int
	err = db.QueryRow(`SELECT count(*), (SELECT count(*) FROM budget_amounts),
		(SELECT count(*) FROM categories), (SELECT count(*) FROM audit_events)
		FROM budget_versions WHERE revision=0 AND status='draft' AND contingency_bps=1000`).Scan(&drafts, &amounts, &cats, &events)
	if err != nil || drafts != 3 || amounts != 0 || cats != 0 || events != 6 {
		t.Fatalf("drafts %d, amounts %d, categories %d, events %d, %v", drafts, amounts, cats, events, err)
	}
}

func TestStarterCategoriesAreShared(t *testing.T) {
	db := fixture(t)
	ctx := t.Context()
	if err := budget.CreateYear(ctx, db, 2027, true); err != nil {
		t.Fatal(err)
	}
	if err := budget.CreateYear(ctx, db, 2028, true); !errors.Is(err, categories.ErrStarter) {
		t.Fatalf("repeat starter list: %v", err)
	}
	if err := budget.CreateYear(ctx, db, 2028, false); err != nil {
		t.Fatal(err)
	}
	list, err := categories.List(ctx, db)
	if err != nil || len(list) != 34 {
		t.Fatalf("got %d categories, %v", len(list), err)
	}
	for i, c := range list {
		if c.ParentID != 0 || c.Used || c.CheckLeaf() != nil || (i < 5 && c.Kind != finance.Income) || (i >= 5 && c.Kind != finance.Expense) {
			t.Fatalf("unexpected category %d: %+v", i, c)
		}
	}
	for i, want := range map[int]string{0: "Misc Income", 4: "Income X", 5: "Electricity", 7: "Telephone, & Net", 23: "Car TP Insce", 33: "X Personal"} {
		if list[i].Name != want {
			t.Errorf("category %d = %q, want %q", i, list[i].Name, want)
		}
	}
	var events int
	if err := db.QueryRow("SELECT count(*) FROM audit_events").Scan(&events); err != nil || events != 38 {
		t.Fatalf("expected 34 categories, two years and two drafts, got %d events: %v", events, err)
	}
}

func TestYearAndStarterRollbackTogether(t *testing.T) {
	db := fixture(t)
	_, err := db.Exec(`CREATE TEMP TRIGGER reject_starter BEFORE INSERT ON audit_events
		WHEN NEW.entity_type='categories' AND NEW.entity_id='34'
		BEGIN SELECT RAISE(ABORT,'last event failed'); END`)
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.CreateYear(t.Context(), db, 2027, true); err == nil {
		t.Fatal("accepted missing audit event")
	}
	var total int
	err = db.QueryRow(`SELECT (SELECT count(*) FROM financial_years) + (SELECT count(*) FROM budget_versions)
		+ (SELECT count(*) FROM categories) + (SELECT count(*) FROM audit_events)`).Scan(&total)
	if err != nil || total != 0 {
		t.Fatalf("partial year creation: %d rows, %v", total, err)
	}
}
