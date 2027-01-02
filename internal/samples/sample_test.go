package samples_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/auth"
	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
	"github.com/AndrewESmith99/Family-Budget/internal/samples"
)

func TestSampleFixtureMatchesApprovedUATFiguresAndDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "family-budget.sqlite3")
	if err := database.Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := auth.CreateAdmin(t.Context(), db, "tester", "correct horse synthetic battery"); err != nil {
		t.Fatal(err)
	}
	if err := samples.Load(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	summary, err := budget.AnnualSummary(t.Context(), db, 2027, 0)
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name string
		got  finance.Cents
		want finance.Cents
	}{
		{"budget expenses", summary.BudgetExpenses.Months[0], 550_000},
		{"actual expenses", summary.ActualExpenses.Months[0], 540_000},
		{"favourable expense variation", summary.VariationExpenses.Months[0], 10_000},
		{"budget surplus", summary.BudgetSurplus.Months[0], 250_000},
		{"actual surplus", summary.ActualSurplus.Months[0], 260_000},
		{"reserve", summary.Reserve.Months[0], 55_000},
		{"adjusted budget surplus", summary.AdjustedBudgetSurplus.Months[0], 195_000},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s = %s, want %s", check.name, check.got.AUD(), check.want.AUD())
		}
	}
	if err := samples.Load(t.Context(), db); !errors.Is(err, samples.ErrExistingData) {
		t.Fatalf("repeat sample load returned %v", err)
	}
}
