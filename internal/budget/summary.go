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
	Year, Revision                                                                       int
	Rows                                                                                 []SummaryRow
	BudgetIncome, BudgetExpenses, BudgetSurplus                                          Period
	ActualIncome, ActualExpenses, ActualSurplus                                          Period
	VariationIncome, VariationExpenses, VariationSurplus, Reserve, AdjustedBudgetSurplus Period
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
	list, err := categories.List(ctx, db)
	if err != nil {
		return out, err
	}
	budgetRows := make(map[int64]Row, len(grid.Rows))
	for _, budgetRow := range grid.Rows {
		budgetRows[budgetRow.ID] = budgetRow
	}
	actualsByCategory := make(map[int64][12]finance.Cents)
	actualRows, err := db.QueryContext(ctx, "SELECT month,category_id,cents FROM monthly_actual WHERE year=?", year)
	if err != nil {
		return out, err
	}
	for actualRows.Next() {
		var month int
		var categoryID int64
		var cents finance.Cents
		if err := actualRows.Scan(&month, &categoryID, &cents); err != nil {
			actualRows.Close()
			return out, err
		}
		months := actualsByCategory[categoryID]
		months[month-1] = cents
		actualsByCategory[categoryID] = months
	}
	if err := actualRows.Err(); err != nil {
		actualRows.Close()
		return out, err
	}
	if err := actualRows.Close(); err != nil {
		return out, err
	}
	categoryByID := make(map[int64]categories.Category, len(list))
	for _, category := range list {
		categoryByID[category.ID] = category
	}
	actualCategoryIDs := make(map[int64]bool, len(actualsByCategory))
	for id := range actualsByCategory {
		for current := categoryByID[id]; current.ID != 0; current = categoryByID[current.ParentID] {
			actualCategoryIDs[current.ID] = true
		}
	}
	rows := make(map[int64]SummaryRow, len(list))
	for _, category := range list {
		row, hasBudget := budgetRows[category.ID]
		months := actualsByCategory[category.ID]
		hasActual := actualCategoryIDs[category.ID]
		if !hasBudget && !hasActual {
			continue
		}
		var period Period
		if hasBudget {
			period = row.Period
		}
		rows[category.ID] = SummaryRow{Category: category, Budget: period, Actual: Period{Months: months}}
	}
	for month := 1; month <= 12; month++ {
		leaves := make(map[int64]finance.Cents)
		for _, category := range list {
			if !category.Leaf {
				continue
			}
			if months, ok := actualsByCategory[category.ID]; ok {
				leaves[category.ID] = months[month-1]
			}
		}
		actuals, err := categories.Rollup(list, leaves)
		if err != nil {
			return out, err
		}
		for _, category := range list {
			row, included := rows[category.ID]
			if !included {
				continue
			}
			id := category.ID
			row.Actual.Months[month-1] = actuals[id]
			row.Variation.Months[month-1], err = finance.Variation(row.Category.Kind, row.Budget.Months[month-1], row.Actual.Months[month-1])
			if err != nil {
				return out, err
			}
			rows[id] = row
			// Count top-level rows only: child rows are already included in their parent.
			if row.Category.ParentID != 0 {
				continue
			}
			actualTotal, variationTotal := &out.ActualExpenses, &out.VariationExpenses
			if row.Category.Kind == finance.Income {
				actualTotal, variationTotal = &out.ActualIncome, &out.VariationIncome
			}
			actualTotal.Months[month-1], err = finance.Sum(actualTotal.Months[month-1], row.Actual.Months[month-1])
			if err != nil {
				return out, err
			}
			variationTotal.Months[month-1], err = finance.Sum(variationTotal.Months[month-1], row.Variation.Months[month-1])
			if err != nil {
				return out, err
			}
		}
	}
	for _, category := range list {
		row, included := rows[category.ID]
		if !included {
			continue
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
	for _, total := range []*Period{&out.BudgetIncome, &out.BudgetExpenses, &out.BudgetSurplus, &out.ActualIncome, &out.ActualExpenses, &out.ActualSurplus, &out.VariationIncome, &out.VariationExpenses} {
		total.Annual, err = finance.Sum(total.Months[:]...)
		if err != nil {
			return out, err
		}
	}
	for i := 0; i < 12; i++ {
		out.ActualSurplus.Months[i], err = finance.Surplus(out.ActualIncome.Months[i], out.ActualExpenses.Months[i])
		if err != nil {
			return out, err
		}
		out.VariationSurplus.Months[i], err = finance.Subtract(out.ActualSurplus.Months[i], out.BudgetSurplus.Months[i])
		if err != nil {
			return out, err
		}
	}
	out.ActualSurplus.Annual, err = finance.Sum(out.ActualSurplus.Months[:]...)
	if err != nil {
		return out, err
	}
	out.VariationSurplus.Annual, err = finance.Sum(out.VariationSurplus.Months[:]...)
	if err != nil {
		return out, err
	}
	return out, nil
}
