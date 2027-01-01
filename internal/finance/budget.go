package finance

import (
	"errors"
	"math/big"
	"regexp"
	"strings"
)

type Kind string

const (
	Income  Kind = "income"
	Expense Kind = "expense"
)

var errNegativeBudget = errors.New("budget amounts must be zero or positive")

// Variation is positive for a favourable result. Actual may include refunds.
func Variation(kind Kind, budget, actual Cents) (Cents, error) {
	if budget < 0 {
		return 0, errNegativeBudget
	}
	switch kind {
	case Income:
		return Subtract(actual, budget)
	case Expense:
		return Subtract(budget, actual)
	default:
		return 0, errors.New("expected an income or expense category")
	}
}

func Surplus(income, expenses Cents) (Cents, error) {
	return Subtract(income, expenses)
}

// AdjustedBudgetSurplus uses the reserve for the same period as the budget.
// Actual surplus and ordinary variations remain independent of the reserve.
func AdjustedBudgetSurplus(budgetSurplus, reserve Cents) (Cents, error) {
	if reserve < 0 {
		return 0, errors.New("contingency must be zero or positive")
	}
	return Subtract(budgetSurplus, reserve)
}

// MonthlyContingency reserves 10% of the month's total budgeted expenses
// for cash-flow planning. Divide before rounding to avoid overflow.
func MonthlyContingency(expenses Cents) (Cents, error) {
	if expenses < 0 {
		return 0, errNegativeBudget
	}
	reserve := expenses / 10
	if expenses%10 >= 5 {
		reserve++
	}
	return reserve, nil
}

// AnnualContingency sums twelve separately rounded reserves, January to December.
func AnnualContingency(monthlyExpenses [12]Cents) (Cents, error) {
	var reserves [12]Cents
	for i, expenses := range monthlyExpenses {
		reserve, err := MonthlyContingency(expenses)
		if err != nil {
			return 0, err
		}
		reserves[i] = reserve
	}
	return Sum(reserves[:]...)
}

var percentPattern = regexp.MustCompile(`^[+-]?[0-9]+(?:\.[0-9]+)?$`)

// AdjustBudget applies a decimal percentage such as "+5" or "-2.75" to
// one leaf-month amount. Round the final amount once, including for decreases.
func AdjustBudget(amount Cents, percent string) (Cents, error) {
	if amount < 0 {
		return 0, errNegativeBudget
	}
	percent = strings.TrimSpace(percent)
	if !percentPattern.MatchString(percent) {
		return 0, errors.New("expected a decimal percentage")
	}
	rate, ok := new(big.Rat).SetString(percent)
	if !ok {
		return 0, errors.New("invalid percentage")
	}
	// Exact rational arithmetic allows the intermediate product to exceed int64.
	rate.Add(rate, big.NewRat(100, 1))
	if rate.Sign() < 0 {
		return 0, errors.New("a budget cannot decrease by more than 100%")
	}
	result := rate.Mul(rate, big.NewRat(int64(amount), 100))
	// For a non-negative amount, truncating after adding half a cent rounds half-up.
	result.Add(result, big.NewRat(1, 2))
	rounded := new(big.Int).Quo(result.Num(), result.Denom())
	if !rounded.IsInt64() {
		return 0, ErrOverflow
	}
	return Cents(rounded.Int64()), nil
}

// ValidateManualActual applies to individual entries, not monthly totals.
func ValidateManualActual(amount Cents, reason string) error {
	if amount == 0 {
		return errors.New("a manual actual must be non-zero")
	}
	if amount < 0 && strings.TrimSpace(reason) == "" {
		return errors.New("a reversal requires a reason")
	}
	return nil
}
