package budget_test

import (
	"errors"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func TestRolloverModes(t *testing.T) {
	ctx := t.Context()
	db, values := sample(t)
	grid := original(t, db)
	if err := budget.SaveOriginal(ctx, db, 2027, grid.Stamp, values); err != nil {
		t.Fatal(err)
	}
	grid = original(t, db)
	if err := budget.PublishOriginal(ctx, db, 2027, grid.Stamp); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		mode    budget.RolloverMode
		percent string
		want    finance.Cents
	}{
		{budget.Unchanged, "", 250000}, {budget.Adjusted, "10", 275000}, {budget.Blank, "", 0},
	} {
		preview, err := budget.PreviewRollover(ctx, db, 2027, 0, 2028+i, tc.mode, tc.percent)
		if err != nil || preview.Amounts[3][0] != tc.want {
			t.Fatalf("%s: %d %v", tc.mode, preview.Amounts[3][0], err)
		}
		if err := budget.Rollover(ctx, db, preview); err != nil {
			t.Fatal(err)
		}
		created, err := budget.Original(ctx, db, 2028+i)
		if err != nil || !created.Complete || created.Rows[2].Months[0] != tc.want {
			t.Fatalf("created %s: %v %v", tc.mode, created.Expenses.Months[0], err)
		}
	}
	if _, err := budget.PreviewRollover(ctx, db, 2027, 0, 2027, budget.Unchanged, ""); !errors.Is(err, budget.ErrDuplicateSource) {
		t.Fatal(err)
	}
}
