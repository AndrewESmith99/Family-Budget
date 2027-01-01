package finance

import (
	"errors"
	"math"
	"testing"
	"time"
)

// UAT-008 to UAT-011 use the fictitious January 2027 workbook figures.
func TestSampleBudget(t *testing.T) {
	budget, err := Sum(250000, 120000, 40000, 60000, 80000)
	if err != nil || budget != 550000 {
		t.Fatalf("budget expenses = %d, %v", budget, err)
	}
	actual, err := Sum(250000, 135000, 35000, 50000, 70000)
	if err != nil || actual != 540000 {
		t.Fatalf("actual expenses = %d, %v", actual, err)
	}
	budgetSurplus, err := Surplus(800000, budget)
	if err != nil || budgetSurplus != 250000 {
		t.Fatalf("budget surplus = %d, %v", budgetSurplus, err)
	}
	actualSurplus, err := Surplus(800000, actual)
	if err != nil || actualSurplus != 260000 {
		t.Fatalf("actual surplus = %d, %v", actualSurplus, err)
	}
	if got, err := Variation(Expense, budget, actual); err != nil || got != 10000 {
		t.Errorf("expense variation = %d, %v", got, err)
	}
	if got, err := Subtract(actualSurplus, budgetSurplus); err != nil || got != 10000 {
		t.Errorf("surplus variation = %d, %v", got, err)
	}
	reserve, err := AnnualContingency([12]Cents{budget})
	if err != nil || reserve != 55000 {
		t.Fatalf("reserve = %d, %v", reserve, err)
	}
	if got, err := AdjustedBudgetSurplus(budgetSurplus, reserve); err != nil || got != 195000 {
		t.Errorf("adjusted budget surplus = %d, %v", got, err)
	}
}

func TestVariation(t *testing.T) {
	for _, tc := range []struct {
		kind                 Kind
		budget, actual, want Cents
	}{
		{Income, 50000, 45000, -5000},
		{Income, 0, 45000, 45000},
		{Expense, 50000, 12000, 38000},
		{Expense, 120000, 135000, -15000},
		{Expense, 50000, 0, 50000},
		{Expense, 0, -5000, 5000},
		{Expense, 0, 0, 0},
	} {
		if got, err := Variation(tc.kind, tc.budget, tc.actual); err != nil || got != tc.want {
			t.Errorf("variation for %+v = %d, %v", tc, got, err)
		}
	}
	if _, err := Variation("unknown", 0, 0); err == nil {
		t.Error("accepted unknown category kind")
	}
	if _, err := Variation(Income, -1, 0); err == nil {
		t.Error("accepted negative budget")
	}
	if _, err := Variation(Expense, math.MaxInt64, -1); !errors.Is(err, ErrOverflow) {
		t.Error("expense variation overflow was not reported")
	}
}

func TestContingencyRounding(t *testing.T) {
	for _, tc := range []struct{ expenses, want Cents }{
		{0, 0}, {4, 0}, {5, 1}, {14, 1}, {15, 2},
		{50000, 5000}, {math.MaxInt64, 922337203685477581},
	} {
		if got, err := MonthlyContingency(tc.expenses); err != nil || got != tc.want {
			t.Errorf("10%% of %d cents = %d, %v, want %d", tc.expenses, got, err, tc.want)
		}
	}
	// January and December each round up to one cent. Rounding the
	// combined expenses once would incorrectly give a single cent.
	if got, err := AnnualContingency([12]Cents{0: 5, 11: 5}); err != nil || got != 2 {
		t.Errorf("annual reserve = %d, %v", got, err)
	}
	if _, err := AnnualContingency([12]Cents{11: -1}); err == nil {
		t.Error("accepted negative December budget")
	}
	if _, err := AdjustedBudgetSurplus(100, -1); err == nil {
		t.Error("accepted negative reserve")
	}
	if _, err := AdjustedBudgetSurplus(math.MinInt64, 1); !errors.Is(err, ErrOverflow) {
		t.Error("adjusted surplus overflow was not reported")
	}
}

func TestAdjustBudget(t *testing.T) {
	for _, tc := range []struct {
		amount  Cents
		percent string
		want    Cents
	}{
		{800000, "+5", 840000},
		{120000, "5", 126000},
		{10000, "10", 11000},
		{10000, "-2.75", 9725},
		{10000, "0.0049", 10000},
		{10000, "0.005", 10001},
		{1, "-50", 1},
		{1, "-50.0001", 0},
		{99, "-100", 0},
		{0, "10", 0},
		{math.MaxInt64, "0", math.MaxInt64},
		{math.MaxInt64, "-50", 4611686018427387904},
	} {
		if got, err := AdjustBudget(tc.amount, tc.percent); err != nil || got != tc.want {
			t.Errorf("adjust %d by %q = %d, %v, want %d", tc.amount, tc.percent, got, err, tc.want)
		}
	}
	for _, percent := range []string{"", "-100.01", "5%", "10/2", "0x10", "1e2", "NaN", "1,2"} {
		if _, err := AdjustBudget(100, percent); err == nil {
			t.Errorf("accepted invalid adjustment %q", percent)
		}
	}
	if _, err := AdjustBudget(-1, "5"); err == nil {
		t.Error("accepted negative source budget")
	}
	if _, err := AdjustBudget(math.MaxInt64, "0.01"); !errors.Is(err, ErrOverflow) {
		t.Error("rollover overflow was not reported")
	}
}

func TestManualActualsAndRefundMonth(t *testing.T) {
	for _, tc := range []struct {
		amount Cents
		reason string
		valid  bool
	}{
		{100, "", true},
		{0, "zero", false},
		{-5000, "", false},
		{-5000, "  ", false},
		{-5000, "Grocery refund", true},
	} {
		if err := ValidateManualActual(tc.amount, tc.reason); (err == nil) != tc.valid {
			t.Errorf("validation of %+v returned %v", tc, err)
		}
	}
	day, err := ParseDate("01/02/2027")
	if err != nil || day.Month() != time.February {
		t.Fatalf("refund date = %v, %v", day, err)
	}
	if got, err := Sum(135000, -5000); err != nil || got != 130000 {
		t.Errorf("year to date groceries = %d, %v", got, err)
	}
}
