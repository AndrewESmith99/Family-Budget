package httpserver

import (
	"net/url"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func TestHistoricalSourceSwitchPagePreviewsAndConfirmsTotals(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	db := h.(*server).db
	if _, err := db.Exec("INSERT INTO financial_years(year) VALUES(2027); INSERT INTO migration_runs VALUES(1,'synthetic.xlsx',lower(hex(zeroblob(32))),'committed',NULL,CURRENT_TIMESTAMP)"); err != nil {
		t.Fatal(err)
	}
	if err := categories.Save(t.Context(), db, categories.Category{Name: "Power", Kind: finance.Expense}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO historical_actuals VALUES(2027,1,1,15000,1,'Actual 10','B2'); INSERT INTO actual_source VALUES(2027,1,1,'historical')"); err != nil {
		t.Fatal(err)
	}
	path := "/years/2027/actual?month=1"
	page := request(t, h, path, session, nil, 200)
	checkPage(t, page, "Switch preview", "historical amount $150.00", "manual amount that would become active $0.00", "Review totals and switch to manual")
	token := csrf(t, request(t, h, path, session, nil, 200), "/years/2027/actual")
	form := url.Values{"csrf": {token}, "action": {"switch-to-manual"}, "category": {"1"}, "historical_cents": {"15000"}, "manual_cents": {"0"}, "reason": {"Replace reviewed historical summary"}}
	request(t, h, path, session, form, 303)
	checkPage(t, request(t, h, path, session, nil, 200), "Power · $0.00", "Add Actual", "AUD amount")
	var historical, manual int
	if err := db.QueryRow("SELECT cents FROM historical_actuals WHERE year=2027 AND month=1 AND category_id=1").Scan(&historical); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM audit_events WHERE entity_type='actual_source' AND action='switch_to_manual'").Scan(&manual); err != nil || historical != 15000 || manual != 1 {
		t.Fatalf("source switch changed evidence or missed audit: historical=%d events=%d err=%v", historical, manual, err)
	}
}
