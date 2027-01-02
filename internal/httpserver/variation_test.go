package httpserver

import (
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/actuals"
	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func TestVariationScreenRequiresPublishedBudgetAndShowsReconciledTotals(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	request(t, h, "/years/2027/variation", session, nil, 404)
	db := h.(*server).db
	if err := budget.CreateYear(t.Context(), db, 2027, false); err != nil {
		t.Fatal(err)
	}
	for _, category := range []categories.Category{{Name: "Pay", Kind: finance.Income}, {Name: "Food", Kind: finance.Expense}} {
		if err := categories.Save(t.Context(), db, category); err != nil {
			t.Fatal(err)
		}
	}
	grid, err := budget.Original(t.Context(), db, 2027)
	if err != nil {
		t.Fatal(err)
	}
	values := budget.Values{1: make([]finance.Cents, 12), 2: make([]finance.Cents, 12)}
	values[1][0], values[2][0] = 800000, 120000
	if err := budget.SaveOriginal(t.Context(), db, 2027, grid.Stamp, values); err != nil {
		t.Fatal(err)
	}
	grid, err = budget.Original(t.Context(), db, 2027)
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.PublishOriginal(t.Context(), db, 2027, grid.Stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := actuals.Create(t.Context(), db, actuals.Cell{Year: 2027, Month: 1, CategoryID: 1}, "2027-01-15", 800000, "Synthetic pay", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := actuals.Create(t.Context(), db, actuals.Cell{Year: 2027, Month: 1, CategoryID: 2}, "2027-01-15", 135000, "Synthetic food", ""); err != nil {
		t.Fatal(err)
	}
	page := request(t, h, "/years/2027/variation", session, nil, 200)
	checkPage(t, page, "2027 Variation", "Income variation", "Expense variation", "Surplus variation", "$1,200.00", "$1,350.00", "-$150.00", "Jan", "Monthly detail for Food")
	request(t, h, "/years/2027/variation?revision=1", session, nil, 404)
	request(t, h, "/years/2027/variation?revision=wat", session, nil, 404)
	request(t, h, "/years/2027/variation/extra", session, nil, 404)
}
