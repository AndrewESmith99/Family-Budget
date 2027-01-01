package budget_test

import (
	"database/sql"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func original(t *testing.T, db *sql.DB) budget.Grid {
	t.Helper()
	grid, err := budget.Original(t.Context(), db, 2027)
	if err != nil {
		t.Fatal(err)
	}
	return grid
}

func sample(t *testing.T) (*sql.DB, budget.Values) {
	t.Helper()
	db := fixture(t)
	ctx := t.Context()
	if err := budget.CreateYear(ctx, db, 2027, false); err != nil {
		t.Fatal(err)
	}
	for _, c := range []categories.Category{
		{Name: "Salary", Kind: finance.Income},
		{Name: "Household", Kind: finance.Expense},
		{Name: "Housing", Kind: finance.Expense, ParentID: 2},
		{Name: "Groceries", Kind: finance.Expense, ParentID: 2},
		{Name: "Utilities", Kind: finance.Expense, ParentID: 2},
		{Name: "Transport", Kind: finance.Expense},
		{Name: "Other", Kind: finance.Expense},
	} {
		if err := categories.Save(ctx, db, c); err != nil {
			t.Fatal(err)
		}
	}
	values := make(budget.Values)
	for id, jan := range map[int64]finance.Cents{1: 800000, 3: 250000, 4: 120000, 5: 40000, 6: 60000, 7: 80000} {
		values[id] = make([]finance.Cents, 12)
		values[id][0] = jan
	}
	return db, values
}

func TestOriginalBudgetLifecycle(t *testing.T) {
	ctx := t.Context()
	db, values := sample(t)
	blank := original(t, db)
	if blank.Complete || blank.Published || len(blank.Rows) != 7 || blank.Expenses.Annual != 0 {
		t.Fatal("expected an empty draft")
	}
	if err := budget.PublishOriginal(ctx, db, 2027, blank.Stamp); !errors.Is(err, budget.ErrIncomplete) {
		t.Fatal(err)
	}
	if err := budget.SaveOriginal(ctx, db, 2027, blank.Stamp, values); err != nil {
		t.Fatal(err)
	}
	grid := original(t, db)
	if grid.Published || !grid.Complete || grid.Rows[1].Annual != 410000 || grid.Rows[1].Months[0] != 410000 {
		t.Fatal("wrong parent or draft state")
	}
	for _, tc := range []struct {
		period budget.Period
		want   finance.Cents
	}{
		{grid.Income, 800000}, {grid.Expenses, 550000}, {grid.Surplus, 250000}, {grid.Reserve, 55000}, {grid.Adjusted, 195000},
	} {
		if tc.period.Months[0] != tc.want || tc.period.Annual != tc.want || tc.period.Months[11] != 0 {
			t.Fatalf("got %+v, want %d", tc.period, tc.want)
		}
	}
	if err := budget.SaveOriginal(ctx, db, 2027, grid.Stamp, values); err != nil {
		t.Fatal(err)
	}
	if err := budget.PublishOriginal(ctx, db, 2027, grid.Stamp); err != nil {
		t.Fatal(err)
	}
	if err := budget.PublishOriginal(ctx, db, 2027, grid.Stamp); !errors.Is(err, budget.ErrPublished) {
		t.Fatal(err)
	}
	if err := budget.SaveOriginal(ctx, db, 2027, grid.Stamp, values); !errors.Is(err, budget.ErrPublished) {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"UPDATE budget_versions SET status='draft'",
		"UPDATE budget_amounts SET cents=0",
		"DELETE FROM budget_amounts",
		"INSERT INTO budget_amounts VALUES(1,2,1,100,NULL,NULL)",
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Fatalf("published snapshot changed via %s", statement)
		}
	}
	var cells, events, published, actuals int
	err := db.QueryRow(`SELECT (SELECT count(*) FROM budget_amounts JOIN current_budget ON current_budget.id=version_id),
		(SELECT count(*) FROM audit_events WHERE entity_type='budget_amounts'),
		(SELECT count(*) FROM audit_events WHERE action='publish' AND reason='Original budget'
		  AND json_extract(before_json,'$.status')='draft' AND json_extract(after_json,'$.status')='published'),
		(SELECT count(*) FROM monthly_actual)`).Scan(&cells, &events, &published, &actuals)
	if err != nil || cells != 72 || events != 72 || published != 1 || actuals != 0 {
		t.Fatalf("cells %d, events %d, publications %d, actuals %d: %v", cells, events, published, actuals, err)
	}
	if err := categories.Archive(ctx, db, 3); err != nil {
		t.Fatal(err)
	}
	if err := categories.Save(ctx, db, categories.Category{Name: "Later", Kind: finance.Expense}); err != nil {
		t.Fatal(err)
	}
	saved := original(t, db)
	if !saved.Published || len(saved.Rows) != 7 || saved.Rows[2].ArchivedAt == "" || saved.Expenses != grid.Expenses || saved.Rows[1].Period != grid.Rows[1].Period {
		t.Fatal("published budget changed after archiving and adding categories")
	}
}

func TestOriginalRejectsInvalidSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(budget.Values)
		want   error
	}{
		{"missing leaf", func(v budget.Values) { delete(v, 3) }, budget.ErrIncomplete},
		{"parent", func(v budget.Values) { v[2] = v[3]; delete(v, 3) }, budget.ErrIncomplete},
		{"unknown", func(v budget.Values) { v[99] = v[3] }, budget.ErrIncomplete},
		{"missing December", func(v budget.Values) { v[1] = v[1][:11] }, budget.ErrIncomplete},
		{"extra month", func(v budget.Values) { v[1] = append(v[1], 0) }, budget.ErrIncomplete},
		{"negative", func(v budget.Values) { v[3][11] = -1 }, budget.ErrAmount},
		{"annual overflow", func(v budget.Values) { v[1][11] = math.MaxInt64 }, finance.ErrOverflow},
		{"parent overflow", func(v budget.Values) { v[3][0] = math.MaxInt64 }, finance.ErrOverflow},
		{"adjusted overflow", func(v budget.Values) { v[7][11] = math.MaxInt64 - 550000 }, finance.ErrOverflow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, values := sample(t)
			blank := original(t, db)
			tc.change(values)
			if err := budget.SaveOriginal(t.Context(), db, 2027, blank.Stamp, values); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if original(t, db).Stamp != blank.Stamp {
				t.Fatal("draft changed")
			}
		})
	}
}

func TestReviewRequiresCurrentDraftAndCategories(t *testing.T) {
	ctx := t.Context()
	db, values := sample(t)
	blank := original(t, db)
	if err := budget.SaveOriginal(ctx, db, 2027, blank.Stamp, values); err != nil {
		t.Fatal(err)
	}
	first := original(t, db)
	values[7][11] = 5
	values[7][0] += 5
	if err := budget.SaveOriginal(ctx, db, 2027, first.Stamp, values); err != nil {
		t.Fatal(err)
	}
	if err := budget.SaveOriginal(ctx, db, 2027, first.Stamp, values); !errors.Is(err, budget.ErrStale) {
		t.Fatal(err)
	}
	if err := budget.PublishOriginal(ctx, db, 2027, first.Stamp); !errors.Is(err, budget.ErrStale) {
		t.Fatal(err)
	}
	second := original(t, db)
	if second.Reserve.Annual != 55002 || second.Reserve.Months[11] != 1 {
		t.Fatal("annual reserve must sum monthly rounding")
	}
	var edits int
	if err := db.QueryRow(`SELECT count(*) FROM audit_events WHERE entity_type='budget_amounts' AND action='edit'
		AND json_extract(before_json,'$.cents')+5=json_extract(after_json,'$.cents')`).Scan(&edits); err != nil || edits != 2 {
		t.Fatalf("edit history: %d, %v", edits, err)
	}
	if err := categories.Save(ctx, db, categories.Category{Name: "New", Kind: finance.Expense}); err != nil {
		t.Fatal(err)
	}
	if err := budget.PublishOriginal(ctx, db, 2027, second.Stamp); !errors.Is(err, budget.ErrStale) {
		t.Fatal(err)
	}
	changed := original(t, db)
	if changed.Complete {
		t.Fatal("new category must be reviewed")
	}
	if err := budget.PublishOriginal(ctx, db, 2027, changed.Stamp); !errors.Is(err, budget.ErrIncomplete) {
		t.Fatal(err)
	}
	values[8] = make([]finance.Cents, 12)
	if err := budget.SaveOriginal(ctx, db, 2027, changed.Stamp, values); err != nil {
		t.Fatal(err)
	}
	reviewed := original(t, db)
	if _, err := db.Exec("DELETE FROM budget_amounts WHERE category_id=8 AND month=12"); err != nil {
		t.Fatal(err)
	}
	if err := budget.PublishOriginal(ctx, db, 2027, reviewed.Stamp); !errors.Is(err, budget.ErrIncomplete) {
		t.Fatal(err)
	}
	_, err := budget.Original(ctx, db, 2027)
	if !errors.Is(err, budget.ErrIncomplete) {
		t.Fatalf("missing December: %v", err)
	}
}

func TestDraftAndPublicationRollbackOnAuditFailure(t *testing.T) {
	ctx := t.Context()
	db, values := sample(t)
	blank := original(t, db)
	if _, err := db.Exec(`CREATE TEMP TRIGGER fail_last BEFORE INSERT ON audit_events
		WHEN NEW.entity_type='budget_amounts' AND NEW.entity_id='1:7:12'
		BEGIN SELECT RAISE(ABORT,'audit failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := budget.SaveOriginal(ctx, db, 2027, blank.Stamp, values); err == nil {
		t.Fatal("draft accepted")
	}
	if blank.Stamp != original(t, db).Stamp {
		t.Fatal("partial draft saved")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_last;
		CREATE TEMP TRIGGER fail_publish BEFORE INSERT ON audit_events
		WHEN NEW.action='publish' BEGIN SELECT RAISE(ABORT,'audit failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := budget.SaveOriginal(ctx, db, 2027, blank.Stamp, values); err != nil {
		t.Fatal(err)
	}
	if err := budget.PublishOriginal(ctx, db, 2027, original(t, db).Stamp); err == nil {
		t.Fatal("publication accepted")
	}
	if original(t, db).Published {
		t.Fatal("audit failure left a published budget")
	}
}

func TestArchiveChecksEveryDraftAndPreservesPublishedAmounts(t *testing.T) {
	ctx := t.Context()
	db, values := sample(t)
	save := func(year int) {
		t.Helper()
		grid, err := budget.Original(ctx, db, year)
		if err != nil {
			t.Fatal(err)
		}
		if err := budget.SaveOriginal(ctx, db, year, grid.Stamp, values); err != nil {
			t.Fatal(err)
		}
	}
	save(2027)
	if err := budget.PublishOriginal(ctx, db, 2027, original(t, db).Stamp); err != nil {
		t.Fatal(err)
	}
	for _, year := range []int{2028, 2029} {
		if err := budget.CreateYear(ctx, db, year, false); err != nil {
			t.Fatal(err)
		}
		values[3][0] = 0
		if year == 2029 {
			values[3][11] = 1
		}
		save(year)
	}
	check := func(wantRows, wantDeletes int) {
		t.Helper()
		var rows, deletes int
		err := db.QueryRow(`SELECT count(*),(SELECT count(*) FROM audit_events WHERE entity_type='budget_amounts'
			AND action='delete' AND reason='Category archived' AND json_extract(before_json,'$.category_id')=3
			AND json_extract(before_json,'$.cents')=0)
			FROM budget_amounts WHERE category_id=3`).Scan(&rows, &deletes)
		if err != nil || rows != wantRows || deletes != wantDeletes {
			t.Fatalf("rows %d deletes %d: %v", rows, deletes, err)
		}
	}
	var validation categories.ValidationError
	if err := categories.Archive(ctx, db, 3); !errors.As(err, &validation) || !strings.Contains(err.Error(), "2029") {
		t.Fatalf("expected blocking year, got %v", err)
	}
	check(36, 0)
	values[3][11] = 0
	save(2029)
	if _, err := db.Exec(`CREATE TEMP TRIGGER block_archive BEFORE INSERT ON audit_events WHEN NEW.action='archive'
		BEGIN SELECT RAISE(ABORT,'audit failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := categories.Archive(ctx, db, 3); err == nil {
		t.Fatal("expected archive rollback")
	}
	check(36, 0)
	if _, err := db.Exec("DROP TRIGGER block_archive"); err != nil {
		t.Fatal(err)
	}
	if err := categories.Archive(ctx, db, 3); err != nil {
		t.Fatal(err)
	}
	check(12, 24)
	if original(t, db).Expenses.Annual != 550000 {
		t.Fatal("published budget changed")
	}
	for _, year := range []int{2028, 2029} {
		grid, err := budget.Original(ctx, db, year)
		if err != nil || !grid.Complete || grid.Expenses.Annual != 300000 {
			t.Fatalf("draft %d: %v", year, err)
		}
		if err := budget.PublishOriginal(ctx, db, year, grid.Stamp); err != nil {
			t.Fatal(err)
		}
	}
}
