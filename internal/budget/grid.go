package budget

import (
	"errors"

	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

var (
	ErrIncomplete = errors.New("enter all twelve amounts for every active leaf category")
	ErrAmount     = errors.New("budget amounts must be zero or positive")
)

// Values holds January to December in order for each leaf. Require exactly
// twelve supplied amounts per row so a missing month cannot become zero.
type Values map[int64][]finance.Cents

type Period struct {
	Months [12]finance.Cents
	Annual finance.Cents
}

type Row struct {
	categories.Category
	Period
}

type Grid struct {
	Year                                         int
	Revision                                     int
	Reason                                       string
	Published                                    bool
	Complete                                     bool
	Stamp                                        string
	Rows                                         []Row
	Income, Expenses, Surplus, Reserve, Adjusted Period
}

// calculate builds the visible rows from the supplied leaf set. This lets
// older published budgets keep archived leaves and omit newer categories.
func calculate(list []categories.Category, values Values) (Grid, error) {
	var grid Grid
	var amounts [12]map[int64]finance.Cents
	for i := range amounts {
		amounts[i] = make(map[int64]finance.Cents, len(values))
	}
	for id, months := range values {
		if len(months) != 12 {
			return Grid{}, ErrIncomplete
		}
		for i, cents := range months {
			if cents < 0 {
				return Grid{}, ErrAmount
			}
			amounts[i][id] = cents
		}
	}
	for i, leaves := range amounts {
		totals, err := categories.Rollup(list, leaves)
		if err != nil {
			return Grid{}, err
		}
		amounts[i] = totals
	}
	for _, c := range list {
		if _, present := amounts[0][c.ID]; !present {
			continue
		}
		row := Row{Category: c}
		for i, totals := range amounts {
			row.Months[i] = totals[c.ID]
		}
		annual, err := finance.Sum(row.Months[:]...)
		if err != nil {
			return Grid{}, err
		}
		row.Annual = annual
		grid.Rows = append(grid.Rows, row)
		// Every leaf contributes to exactly one top-level category.
		if c.ParentID == 0 {
			total := &grid.Expenses
			if c.Kind == finance.Income {
				total = &grid.Income
			}
			for i, cents := range row.Months {
				total.Months[i], err = finance.Sum(total.Months[i], cents)
				if err != nil {
					return Grid{}, err
				}
			}
		}
	}
	for i, expense := range grid.Expenses.Months {
		surplus, err := finance.Surplus(grid.Income.Months[i], expense)
		if err != nil {
			return Grid{}, err
		}
		reserve, err := finance.MonthlyContingency(expense)
		if err != nil {
			return Grid{}, err
		}
		adjusted, err := finance.AdjustedBudgetSurplus(surplus, reserve)
		if err != nil {
			return Grid{}, err
		}
		grid.Surplus.Months[i], grid.Reserve.Months[i], grid.Adjusted.Months[i] = surplus, reserve, adjusted
	}
	for _, total := range []*Period{&grid.Income, &grid.Expenses, &grid.Surplus, &grid.Reserve, &grid.Adjusted} {
		annual, err := finance.Sum(total.Months[:]...)
		if err != nil {
			return Grid{}, err
		}
		total.Annual = annual
	}
	return grid, nil
}
