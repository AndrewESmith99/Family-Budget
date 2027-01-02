package categories

import (
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func tree(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tree.db")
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
	for _, c := range []Category{
		{Name: "Household", Kind: finance.Expense},
		{Name: "Services", Kind: finance.Expense, ParentID: 1},
		{Name: " Gas ", Kind: finance.Expense, ParentID: 2, Order: 20},
		{Name: "Power", Kind: finance.Expense, ParentID: 2, Order: 10},
		{Name: "Salary", Kind: finance.Income},
	} {
		if err := Save(t.Context(), db, c); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestHierarchyAndRollup(t *testing.T) {
	db := tree(t)
	ctx := t.Context()
	list, err := List(ctx, db)
	if err != nil || len(list) != 5 {
		t.Fatalf("list: %v, %v", list, err)
	}
	if list[0].Name != "Salary" || list[3].Path != "Household / Services / Power" || list[4].Name != "Gas" {
		t.Fatalf("unexpected order: %+v", list)
	}
	if list[1].CheckLeaf() != ErrLeaf || list[2].CheckLeaf() != ErrLeaf || list[3].CheckLeaf() != nil {
		t.Fatal("incorrect leaf detection")
	}
	totals, err := Rollup(list, map[int64]finance.Cents{3: 10000, 4: 20000})
	if err != nil || totals[1] != 30000 || totals[2] != 30000 || len(totals) != 4 {
		t.Fatalf("totals: %v, %v", totals, err)
	}
	if _, err := Rollup(list, map[int64]finance.Cents{2: 30000, 3: 10000}); !errors.Is(err, ErrLeaf) {
		t.Fatalf("parent posting: %v", err)
	}
	if _, err := Rollup(list, map[int64]finance.Cents{9: 0}); !errors.Is(err, ErrMissing) {
		t.Fatalf("unknown leaf: %v", err)
	}
	if _, err := Rollup(list, map[int64]finance.Cents{3: math.MaxInt64, 4: 1}); !errors.Is(err, finance.ErrOverflow) {
		t.Fatalf("overflow: %v", err)
	}
	gas := list[4]
	gas.Order = 1
	if err := Save(ctx, db, gas); err != nil {
		t.Fatal(err)
	}
	list, err = List(ctx, db)
	if err != nil || list[3].Name != "Gas" {
		t.Fatalf("reordering failed: %v, %v", list, err)
	}
	gas.ParentID = 0
	gas.Kind = finance.Income
	if err := Save(ctx, db, gas); err != nil {
		t.Fatalf("unused leaf move: %v", err)
	}
	var changed int
	err = db.QueryRow(`SELECT count(*) FROM audit_events WHERE entity_id='3' AND action='edit'
		AND json_extract(before_json,'$.parent_id')=2 AND json_type(after_json,'$.parent_id')='null'`).Scan(&changed)
	if err != nil || changed != 1 {
		t.Fatalf("missing move audit: %d, %v", changed, err)
	}
}

func TestInvalidChangesAreRejected(t *testing.T) {
	db := tree(t)
	ctx := t.Context()
	for _, tc := range []struct {
		cat  Category
		want error
	}{
		{Category{ID: 1, Name: "Household", Kind: finance.Expense, ParentID: 1}, ErrCycle},
		{Category{ID: 1, Name: "Household", Kind: finance.Expense, ParentID: 3}, ErrCycle},
		{Category{ID: 1, Name: "Household", Kind: finance.Income}, ErrKind},
		{Category{Name: "Other", Kind: finance.Expense, ParentID: 5}, ErrKind},
		{Category{Name: "Other", Kind: finance.Income, ParentID: 99}, ErrMissing},
		{Category{Name: " gas ", Kind: finance.Expense, ParentID: 2}, ErrDuplicate},
		{Category{Name: "Other", Kind: "invalid"}, ErrKind},
		{Category{ID: 99, Name: "Other", Kind: finance.Expense}, ErrMissing},
	} {
		if err := Save(ctx, db, tc.cat); !errors.Is(err, tc.want) {
			t.Errorf("%+v: got %v, want %v", tc.cat, err, tc.want)
		}
	}
	if err := Archive(ctx, db, 2); !errors.Is(err, ErrParent) {
		t.Errorf("archive with active children: %v", err)
	}
	var events int
	if err := db.QueryRow("SELECT count(*) FROM audit_events").Scan(&events); err != nil || events != 5 {
		t.Fatalf("unexpected events: %d, %v", events, err)
	}
	if err := Save(ctx, db, Category{Name: "Gas", Kind: finance.Expense, ParentID: 1}); err != nil {
		t.Fatalf("distinct sibling groups: %v", err)
	}
}

func TestPreserveUsedLeavesAndTheirAncestors(t *testing.T) {
	for _, tc := range []struct{ name, seed string }{
		{"draft amount", `INSERT INTO budget_versions(id,year,revision,reason) VALUES(1,2027,0,'Fixture');
			INSERT INTO budget_amounts(version_id,category_id,month,cents) VALUES(1,3,1,10000)`},
		{"published budget", `INSERT INTO budget_versions(id,year,revision,reason) VALUES(1,2027,0,'Fixture');
			INSERT INTO budget_amounts(version_id,category_id,month,cents) VALUES(1,3,1,0);
			WITH RECURSIVE months(month) AS (SELECT 2 UNION ALL SELECT month+1 FROM months WHERE month<12)
			INSERT INTO budget_amounts(version_id,category_id,month,cents) SELECT 1,3,month,0 FROM months;
			UPDATE budget_versions SET status='published'`},
		{"soft-deleted actual", `INSERT INTO manual_actuals(entry_date,category_id,cents,description,deleted_at,deleted_reason)
			VALUES('2027-01-01',3,10000,'Fixture',CURRENT_TIMESTAMP,'Fixture')`},
		{"historical actual", `INSERT INTO migration_runs VALUES(1,'sample.xlsx',lower(hex(zeroblob(32))),'committed',NULL,CURRENT_TIMESTAMP);
			INSERT INTO historical_actuals VALUES(2027,1,3,10000,1,'Actual','B2')`},
		{"historical variation", `INSERT INTO migration_runs VALUES(1,'sample.xlsx',lower(hex(zeroblob(32))),'committed',NULL,CURRENT_TIMESTAMP);
			INSERT INTO historical_variations VALUES(2027,1,3,10000,1,'Variation','B2')`},
		{"source selection", `INSERT INTO actual_source VALUES(2027,1,3,'manual')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := tree(t)
			ctx := t.Context()
			if _, err := db.Exec(tc.seed); err != nil {
				t.Fatal(err)
			}
			for _, c := range []Category{
				{ID: 3, Name: "Gas", Kind: finance.Expense},
				{ID: 3, Name: "Gas", Kind: finance.Income},
				{ID: 2, Name: "Services", Kind: finance.Expense},
				{ID: 4, Name: "Power", Kind: finance.Expense, ParentID: 3},
				{Name: "New", Kind: finance.Expense, ParentID: 3},
			} {
				if err := Save(ctx, db, c); !errors.Is(err, ErrHistory) {
					t.Errorf("history changed by %+v: %v", c, err)
				}
			}
			if err := Save(ctx, db, Category{Name: "Future gas", Kind: finance.Expense, ParentID: 2}); err != nil {
				t.Fatal(err)
			}
			if err := Save(ctx, db, Category{Name: "New", Kind: finance.Expense, ParentID: 6}); err != nil {
				t.Fatal(err)
			}
			if tc.name == "draft amount" {
				var validation ValidationError
				if err := Archive(ctx, db, 3); !errors.As(err, &validation) {
					t.Fatalf("expected non-zero draft to block archival, got %v", err)
				}
				return
			}
			if err := Archive(ctx, db, 3); err != nil {
				t.Fatal(err)
			}
			if err := Archive(ctx, db, 3); !errors.Is(err, ErrMissing) {
				t.Fatal("repeat archive accepted")
			}
			if err := Save(ctx, db, Category{Name: "Gas", Kind: finance.Expense, ParentID: 2}); !errors.Is(err, ErrDuplicate) {
				t.Fatalf("reusing archived sibling name: %v", err)
			}
			list, err := List(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			var found bool
			for _, c := range list {
				if c.ID == 3 {
					found = c.ParentID == 2 && c.Kind == finance.Expense && c.Used && c.Leaf && c.ArchivedAt != "" && c.CheckLeaf() == ErrLeaf
				}
			}
			totals, err := Rollup(list, map[int64]finance.Cents{3: 10000})
			if !found || err != nil || totals[1] != 10000 || totals[6] != 0 {
				t.Fatalf("lost archived history: %v, %v", totals, err)
			}
		})
	}
}
