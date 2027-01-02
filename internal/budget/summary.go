package budget

import (
	"context"
	"database/sql"
	"errors"

	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

var ErrNoPublished = errors.New("publish an original budget before calculating Variation")

type SummaryRow struct {
	Category                  categories.Category
	Budget, Actual, Variation Period
}
type Summary struct {
	Year, Revision                                                     int
	Rows                                                               []SummaryRow
	BudgetIncome, BudgetExpenses, BudgetSurplus                        Period
	ActualIncome, ActualExpenses, ActualSurplus                        Period
	VariationIncome, VariationExpenses, Reserve, AdjustedBudgetSurplus Period
}

func AnnualSummary(ctx context.Context, db *sql.DB, year, revision int) (Summary, error) {
	grid, err := RevisionGrid(ctx, db, year, revision)
	if err != nil {
		return Summary{}, err
	}
	if !grid.Published {
		return Summary{}, ErrNoPublished
	}
	out := Summary{Year: year, Revision: revision, BudgetIncome: grid.Income, BudgetExpenses: grid.Expenses, BudgetSurplus: grid.Surplus, Reserve: grid.Reserve, AdjustedBudgetSurplus: grid.Adjusted}
	if err != nil {
		return out, err
	}
	for _, budgetRow := range grid.Rows {
		if !budgetRow.Leaf {
			continue
		}
		row := SummaryRow{Category: budgetRow.Category, Budget: budgetRow.Period}
		for month := 1; month <= 12; month++ {
			err := db.QueryRowContext(ctx, "SELECT cents FROM monthly_actual WHERE year=? AND month=? AND category_id=?", year, month, row.Category.ID).Scan(&row.Actual.Months[month-1])
			if errors.Is(err, sql.ErrNoRows) {
				err = nil
			}
			if err != nil {
				return out, err
			}
			row.Variation.Months[month-1], err = finance.Variation(row.Category.Kind, row.Budget.Months[month-1], row.Actual.Months[month-1])
			if err != nil {
				return out, err
			}
		}
		row.Actual.Annual, err = finance.Sum(row.Actual.Months[:]...)
		if err != nil {
			return out, err
		}
		row.Variation.Annual, err = finance.Sum(row.Variation.Months[:]...)
		if err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}
