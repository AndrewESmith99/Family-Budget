package httpserver

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
)

const budgetPath = "/years/2027/budget"

func budgetForm(t *testing.T, h http.Handler, session *http.Cookie, path string) (url.Values, string) {
	t.Helper()
	res := request(t, h, path, session, nil, 200)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	start := strings.Index(page, `<form action="`+budgetPath+`" method="post">`)
	if start < 0 {
		t.Fatal("missing budget form")
	}
	form := url.Values{}
	for _, m := range regexp.MustCompile(`name="([^"]+)" value="([^"]*)"`).FindAllStringSubmatch(page[start:], -1) {
		form.Add(m[1], html.UnescapeString(m[2]))
	}
	return form, page
}

func TestBudgetForms(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	request(t, h, budgetPath, session, nil, 404)
	request(t, h, "/years/02027/budget", session, nil, 404)
	request(t, h, budgetPath, nil, url.Values{}, 401)
	request(t, h, budgetPath, session, url.Values{}, 403)
	db := h.(*server).db
	if err := budget.CreateYear(t.Context(), db, 2027, false); err != nil {
		t.Fatal(err)
	}
	checkPage(t, request(t, h, "/", session, nil, 200), `href="/years/2027/budget"`)
	checkPage(t, request(t, h, budgetPath, session, nil, 200), "Add a category", "Jan", "Dec", "$0.00")
	if _, err := db.Exec(`INSERT INTO categories(id,parent_id,kind,name) VALUES
		(1,NULL,'income','Salary'),(2,NULL,'expense','Home'),(3,2,'expense','Power & gas'),(4,2,'expense','Water')`); err != nil {
		t.Fatal(err)
	}

	form, page := budgetForm(t, h, session, budgetPath)
	if len(form) != 39 || form.Get("action") != "save" || form.Get("amount_4_12") != "0.00" || form.Has("amount_2_1") ||
		!strings.Contains(page, "Home / Power &amp; gas · Jan · AUD") || !strings.Contains(page, "<strong>TEST</strong>") {
		t.Fatalf("incorrect blank grid, %d fields", len(form))
	}
	form.Set("amount_1_1", "$8,000.00")
	form.Set("amount_3_1", "100")
	form.Set("amount_4_1", "200")
	form.Set("amount_4_12", "0.05")
	request(t, h, "/years/2028/budget", session, form, 403)
	form.Set("amount_2_1", "300")
	request(t, h, budgetPath, session, form, 422)
	form.Del("amount_2_1")
	form.Del("amount_4_12")
	request(t, h, budgetPath, session, form, 422)
	form["amount_4_12"] = []string{"1", "2"}
	request(t, h, budgetPath, session, form, 422)
	for _, invalid := range []string{"", "-1", "1.235", `"><script>`} {
		form.Set("amount_4_12", invalid)
		checkPage(t, request(t, h, budgetPath, session, form, 422), "Home / Water · Dec", `aria-invalid="true"`, `value="$8,000.00"`)
	}
	grid, err := budget.Original(t.Context(), db, 2027)
	if err != nil || grid.Complete || grid.Expenses.Annual != 0 {
		t.Fatal("invalid form changed the draft")
	}
	form.Set("amount_4_12", "0.05")
	res := request(t, h, budgetPath, session, form, 303)
	if res.Header.Get("Location") != budgetPath+"?review=1&revision=0" {
		t.Fatal("expected saved review")
	}
	request(t, h, budgetPath, session, form, 409)
	review, page := budgetForm(t, h, session, budgetPath+"?review=1&revision=0")
	if len(review) != 3 || review.Get("action") != "publish" || !strings.Contains(page, "$300.05") || !strings.Contains(page, "$30.01") || !strings.Contains(page, "$7,669.94") {
		t.Fatalf("wrong review, %d fields", len(review))
	}
	review.Set("amount_1_1", "0")
	request(t, h, budgetPath, session, review, 422)
	review.Del("amount_1_1")
	edit, _ := budgetForm(t, h, session, budgetPath)
	edit.Set("amount_1_1", "9000")
	request(t, h, budgetPath, session, edit, 303)
	request(t, h, budgetPath, session, review, 409)
	review, _ = budgetForm(t, h, session, budgetPath+"?review=1&revision=0")
	request(t, h, budgetPath, session, review, 303)
	request(t, h, budgetPath, session, review, 409)
	published, page := budgetForm(t, h, session, budgetPath)
	if !published.Has("stamp") || !strings.Contains(page, "Published · Revision 0") || !strings.Contains(page, "$9,000.00") {
		t.Fatal("expected locked budget")
	}
}

func TestFullWorkbookGrid(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	db := h.(*server).db
	if err := budget.CreateYear(t.Context(), db, 2027, true); err != nil {
		t.Fatal(err)
	}
	form, _ := budgetForm(t, h, session, budgetPath)
	if len(form) != 411 {
		t.Fatalf("got %d form keys", len(form))
	}
	for category := 1; category <= 34; category++ {
		for m := 1; m <= 12; m++ {
			form.Set(fmt.Sprintf("amount_%d_%d", category, m), "$1,234,567,890,123.45")
		}
	}
	if len(form.Encode()) <= 16<<10 {
		t.Fatal("fixture too small to check body limit")
	}
	request(t, h, budgetPath, session, form, 303)
	review, _ := budgetForm(t, h, session, budgetPath+"?review=1&revision=0")
	request(t, h, budgetPath, session, review, 303)
	grid, err := budget.Original(t.Context(), db, 2027)
	if err != nil || !grid.Published || grid.Expenses.Annual != 29*12*123456789012345 {
		t.Fatalf("incorrect published expenses %v, %v", grid.Expenses.Annual, err)
	}
}

func TestRevisionForms(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	db := h.(*server).db
	if err := budget.CreateYear(t.Context(), db, 2027, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO categories(id,kind,name) VALUES(1,'income','Salary'),(2,'expense','Home')`); err != nil {
		t.Fatal(err)
	}
	form, _ := budgetForm(t, h, session, budgetPath)
	form.Set("amount_1_1", "8000")
	form.Set("amount_2_1", "5000")
	request(t, h, budgetPath, session, form, 303)
	review, _ := budgetForm(t, h, session, budgetPath+"?revision=0&review=1")
	request(t, h, budgetPath, session, review, 303)
	page := request(t, h, budgetPath, session, nil, 200)
	checkPage(t, page, "Create a revision", "Revision 0 · Published")
	published, _ := budgetForm(t, h, session, budgetPath)
	revisionForm := url.Values{"csrf": {csrf(t, request(t, h, budgetPath, session, nil, 200), budgetPath)}, "stamp": {published.Get("stamp")}, "action": {"create"}, "reason": {"Annual review"}}
	res := request(t, h, budgetPath, session, revisionForm, 303)
	if res.Header.Get("Location") != budgetPath+"?revision=1" {
		t.Fatal("revision not opened")
	}
	checkPage(t, request(t, h, budgetPath+"?revision=1", session, nil, 200), "Revision 1 · Draft", "Reason: Annual review", "$8,000.00")
	discard := url.Values{"csrf": {csrf(t, request(t, h, budgetPath+"?revision=1", session, nil, 200), budgetPath)}, "stamp": {budgetFormStamp(t, h, session, budgetPath+"?revision=1")}, "action": {"discard"}}
	request(t, h, budgetPath+"?revision=1", session, discard, 303)
	request(t, h, budgetPath+"?revision=1", session, nil, 404)
}

func budgetFormStamp(t *testing.T, h http.Handler, session *http.Cookie, path string) string {
	t.Helper()
	form, _ := budgetForm(t, h, session, path)
	return form.Get("stamp")
}
