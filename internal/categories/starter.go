package categories

import (
	"context"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

// Approved labels in workbook order. The source file and its financial
// cells are never needed at runtime.
var starter = []struct {
	kind  finance.Kind
	names []string
}{
	{finance.Expense, []string{
		"Electricity", "Gas", "Telephone, & Net", "Rates", "Water Rates",
		"Dentist", "Pharmacy", "Medical", "Optical", "Health Insurance",
		"Haircuts", "PO Box", "House and Contents Insce", "Gifts",
		"Newspaper Subscription", "Car NRMA M/ship", "Car Maintenance",
		"Car Insce", "Car TP Insce", "Petrol", "Garden", "Home Maintenance",
		"Sundry Expenses", "Travel", "Capital Expenses", "Eating Out",
		"Housekeeping", "Y Personal", "X Personal",
	}},
	{finance.Income, []string{"Misc Income", "Super", "Interest", "Income Y", "Income X"}},
}

// AddStarter is part of the year creation transaction. Categories are
// shared across years, so never merge or overwrite an existing tree.
func AddStarter(ctx context.Context, tx audit.Tx) ([]audit.Event, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM categories)").Scan(&exists); err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrStarter
	}
	var events []audit.Event
	for _, group := range starter {
		for i, name := range group.names {
			event, err := insert(ctx, tx, Category{Name: name, Kind: group.kind, Order: (i + 1) * 10})
			if err != nil {
				return nil, err
			}
			events = append(events, event)
		}
	}
	return events, nil
}
