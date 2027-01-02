package httpserver

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func checkPage(t *testing.T, res *http.Response, parts ...string) {
	t.Helper()
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		if !strings.Contains(string(data), part) {
			t.Errorf("page is missing %q in %s", part, data)
		}
	}
}

func TestYearForms(t *testing.T) {
	h, password := newHandler(t)
	request(t, h, "/categories", nil, nil, 303)
	request(t, h, "/years", nil, url.Values{"year": {"2027"}}, 401)
	session := signIn(t, h, password)
	page := request(t, h, "/", session, nil, 200)
	form := url.Values{"year": {"2027"}, "starter": {"yes"}}
	request(t, h, "/years", session, form, 403)
	form.Set("csrf", csrf(t, page, "/years"))
	request(t, h, "/categories", session, form, 403)
	res := request(t, h, "/years", session, form, 303)
	if res.Header.Get("Location") != "/years?year=2027" {
		t.Fatal("year was not selected")
	}
	checkPage(t, request(t, h, "/years?year=2027", session, nil, 200), "01/01/2027 – 31/12/2027", "<strong>34</strong>")
	request(t, h, "/years", session, form, 422)
	form.Set("year", "2028")
	request(t, h, "/years", session, form, 422)
	request(t, h, "/years?year=2028", session, nil, 404)
	form.Del("starter")
	request(t, h, "/years", session, form, 303)
	checkPage(t, request(t, h, "/", session, nil, 200), "2028 budget", "2027</a>")
	checkPage(t, request(t, h, "/years?year=2027", session, nil, 200), "2027 budget")
	checkPage(t, request(t, h, "/categories", session, nil, 200), "Telephone, &amp; Net", "Electricity", "Misc Income", "Income X")
}

func TestCategoryForms(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	yearToken := csrf(t, request(t, h, "/", session, nil, 200), "/years")
	checkPage(t, request(t, h, "/years", session, url.Values{"year": {"02027"}, "csrf": {yearToken}}, 422),
		`value="02027"`, `name="starter" value="yes">`)
	request(t, h, "/years", session, url.Values{"year": {"2027"}, "csrf": {yearToken}}, 303)
	checkPage(t, request(t, h, "/", session, nil, 200), "<strong>0</strong>")
	token := csrf(t, request(t, h, "/categories", session, nil, 200), "/categories")
	form := url.Values{"csrf": {token}, "id": {"0"}, "action": {"save"}, "kind": {"expense"}, "parent": {"0"}, "order": {"10"}, "name": {"Household"}}
	request(t, h, "/categories", session, form, 303)
	form.Set("parent", "1")
	form.Set("name", "A&B <Water>")
	request(t, h, "/categories", session, form, 303)
	checkPage(t, request(t, h, "/categories?edit=2", session, nil, 200), "Household / A&amp;B &lt;Water&gt;", "Confirm archive")
	form.Set("id", "1")
	form.Set("parent", "2")
	form.Set("name", "Household")
	checkPage(t, request(t, h, "/categories", session, form, 422), "descendants")
	form.Set("action", "archive")
	checkPage(t, request(t, h, "/categories", session, form, 422), "Archive Household?", "active subcategories")
	form.Set("id", "2")
	request(t, h, "/categories", session, form, 303)
	checkPage(t, request(t, h, "/categories", session, nil, 200), "Archived")
	request(t, h, "/categories?edit=2", session, nil, 404)
}

func TestSeparateParentForUsedLeaf(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	db := h.(*server).db
	_, err := db.Exec(`INSERT INTO financial_years VALUES(2027);
		INSERT INTO categories(id,parent_id,kind,name) VALUES(1,NULL,'income','Work'),(2,1,'income','Pay');
		INSERT INTO manual_actuals(entry_date,category_id,cents,description)
		VALUES('2027-01-02',2,10000,'Synthetic entry')`)
	if err != nil {
		t.Fatal(err)
	}
	checkPage(t, request(t, h, "/categories?edit=2", session, nil, 200), "/categories?separate=2#editor")
	checkPage(t, request(t, h, "/categories?separate=2", session, nil, 200), "Work / Pay", `value="income" selected`, `value="1" selected`, `name="id" value="0"`)
	token := csrf(t, request(t, h, "/categories", session, nil, 200), "/categories")
	form := url.Values{"csrf": {token}, "id": {"0"}, "action": {"save"}, "kind": {"income"}, "parent": {"2"}, "order": {"10"}, "name": {"Future pay"}}
	request(t, h, "/categories", session, form, 422)
	form.Set("parent", "1")
	request(t, h, "/categories", session, form, 303)
	form.Set("parent", "3")
	form.Set("name", "New pay")
	request(t, h, "/categories", session, form, 303)
	checkPage(t, request(t, h, "/categories", session, nil, 200), "Work / Pay", "Work / Future pay / New pay")
	var cents int
	if err := db.QueryRow("SELECT cents FROM monthly_actual WHERE category_id=2").Scan(&cents); err != nil || cents != 10000 {
		t.Fatalf("original entry changed: %d, %v", cents, err)
	}
}
