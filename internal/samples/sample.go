// Package samples loads the deterministic TEST-only acceptance fixture.
package samples

import (
	"context"
	"database/sql"
	"errors"

	"github.com/AndrewESmith99/Family-Budget/internal/actuals"
	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

var ErrExistingData = errors.New("sample data is available only in an otherwise empty database")

// Load adds the documented synthetic 2027 UAT fixture without replacing
// existing categories, years, migration runs or Actuals.
func Load(ctx context.Context, db *sql.DB) error {
	var occupied bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM financial_years)
		OR EXISTS(SELECT 1 FROM categories)
		OR EXISTS(SELECT 1 FROM migration_runs)
		OR EXISTS(SELECT 1 FROM budget_versions)
		OR EXISTS(SELECT 1 FROM budget_amounts)
		OR EXISTS(SELECT 1 FROM manual_actuals)
		OR EXISTS(SELECT 1 FROM historical_actuals)
		OR EXISTS(SELECT 1 FROM historical_variations)
		OR EXISTS(SELECT 1 FROM actual_source)`).Scan(&occupied); err != nil {
		return err
	}
	if occupied {
		return ErrExistingData
	}
	if err := budget.CreateYear(ctx, db, 2027, false); err != nil {
		return err
	}
	for _, category := range []categories.Category{
		{Name: "Salary", Kind: finance.Income},
		{Name: "Housing", Kind: finance.Expense},
		{Name: "Groceries", Kind: finance.Expense},
		{Name: "Utilities", Kind: finance.Expense},
		{Name: "Transport", Kind: finance.Expense},
		{Name: "Other", Kind: finance.Expense},
	} {
		if err := categories.Save(ctx, db, category); err != nil {
			return err
		}
	}
	items, err := categories.List(ctx, db)
	if err != nil {
		return err
	}
	values := make(budget.Values, len(items))
	for _, category := range items {
		values[category.ID] = make([]finance.Cents, 12)
		switch category.Name {
		case "Salary":
			values[category.ID][0] = 800_000
		case "Housing":
			values[category.ID][0] = 250_000
		case "Groceries":
			values[category.ID][0] = 120_000
		case "Utilities":
			values[category.ID][0] = 40_000
		case "Transport":
			values[category.ID][0] = 60_000
		case "Other":
			values[category.ID][0] = 80_000
		}
	}
	grid, err := budget.Original(ctx, db, 2027)
	if err != nil {
		return err
	}
	if err := budget.SaveOriginal(ctx, db, 2027, grid.Stamp, values); err != nil {
		return err
	}
	grid, err = budget.Original(ctx, db, 2027)
	if err != nil {
		return err
	}
	if err := budget.PublishOriginal(ctx, db, 2027, grid.Stamp); err != nil {
		return err
	}
	for _, entry := range []struct {
		category string
		cents    finance.Cents
	}{{"Salary", 800_000}, {"Housing", 250_000}, {"Groceries", 135_000}, {"Utilities", 35_000}, {"Transport", 50_000}, {"Other", 70_000}} {
		var categoryID int64
		if err := db.QueryRowContext(ctx, "SELECT id FROM categories WHERE name=? AND archived_at IS NULL", entry.category).Scan(&categoryID); err != nil {
			return err
		}
		if _, err := actuals.Create(ctx, db, actuals.Cell{Year: 2027, Month: 1, CategoryID: categoryID}, "15/01/2027", entry.cents, "TEST sample fixture", ""); err != nil {
			return err
		}
	}
	return nil
}
