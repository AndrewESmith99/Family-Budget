package httpserver

import (
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

func publishFixture(t *testing.T, h *server) {
	t.Helper()
	ctx := t.Context()
	if err := budget.CreateYear(ctx, h.db, 2027, false); err != nil {
		t.Fatal(err)
	}
	if err := categories.Save(ctx, h.db, categories.Category{Name: "Salary", Kind: finance.Income}); err != nil {
		t.Fatal(err)
	}
	if err := categories.Save(ctx, h.db, categories.Category{Name: "Bills", Kind: finance.Expense}); err != nil {
		t.Fatal(err)
	}
	g, err := budget.Original(ctx, h.db, 2027)
	if err != nil {
		t.Fatal(err)
	}
	values := budget.Values{1: make([]finance.Cents, 12), 2: make([]finance.Cents, 12)}
	values[1][0] = 800000
	values[2][0] = 10000
	if err := budget.SaveOriginal(ctx, h.db, 2027, g.Stamp, values); err != nil {
		t.Fatal(err)
	}
	g, err = budget.Original(ctx, h.db, 2027)
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.PublishOriginal(ctx, h.db, 2027, g.Stamp); err != nil {
		t.Fatal(err)
	}
}

func TestRolloverForm(t *testing.T) {
	handler, password := newHandler(t)
	session := signIn(t, handler, password)
	h := handler.(*server)
	publishFixture(t, h)
	page := request(t, handler, "/rollover", nil, nil, 303)
	if page.Header.Get("Location") != "/login" {
		t.Fatal("private rollover page exposed")
	}
	res := request(t, handler, "/rollover", session, nil, 200)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(body), "Rollover budget") {
		t.Fatalf("rollover response: %s", body)
	}
	token := csrf(t, request(t, handler, "/rollover", session, nil, 200), "/rollover")
	form := url.Values{"csrf": {token}, "source": {"2027:0"}, "target": {"2028"}, "mode": {"adjusted"}, "percent": {"10"}, "action": {"preview"}}
	checkPage(t, request(t, handler, "/rollover", session, form, 200), "Preview · 2028", "Income", "Expenses")
	form.Set("action", "confirm")
	form.Set("confirm", "ready")
	res = request(t, handler, "/rollover", session, form, 303)
	if res.Header.Get("Location") != "/years?year=2028" {
		t.Fatal("rollover did not open new year")
	}
	g, err := budget.Original(t.Context(), h.db, 2028)
	if err != nil || !g.Complete || g.Income.Months[0] != 880000 || g.Expenses.Months[0] != 11000 {
		t.Fatalf("rollover result: %+v %v", g, err)
	}
	form.Set("action", "preview")
	form.Del("confirm")
	form.Set("target", "2028")
	checkPage(t, request(t, handler, "/rollover", session, form, 200), "already exists")
	form.Set("target", "2027")
	checkPage(t, request(t, handler, "/rollover", session, form, 200), "different")
	form.Set("target", "2029")
	form.Set("percent", "-101")
	checkPage(t, request(t, handler, "/rollover", session, form, 200), "valid rollover method")
	form.Set("mode", "blank")
	form.Set("percent", "")
	checkPage(t, request(t, handler, "/rollover", session, form, 200), "Preview · 2029", "Expenses $0.00")
	if strings.Contains(form.Encode(), "800000") {
		t.Fatal("raw cents leaked into form")
	}
}
