package httpserver

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
	"github.com/xuri/excelize/v2"
)

func TestMigrationPreviewIsAuthenticatedAndDoesNotWriteFinancialData(t *testing.T) {
	h, password := newHandler(t)
	request(t, h, "/migration", nil, nil, 303)
	session := signIn(t, h, password)
	page := request(t, h, "/migration", session, nil, 200)
	checkPage(t, page, "Excel migration preview", `value="2010"`, "20 MiB")
	token := migrationCSRF(t, request(t, h, "/migration", session, nil, 200))
	db := h.(*server).db
	for _, category := range []categories.Category{
		{Name: "Power", Kind: finance.Expense}, {Name: "Pay", Kind: finance.Income},
	} {
		if err := categories.Save(t.Context(), db, category); err != nil {
			t.Fatal(err)
		}
	}
	form, contentType := migrationForm(t, token, "2010", map[int]string{37: "2"}, syntheticMigrationWorkbook(t))
	res := migrationRequest(t, h, session, form, contentType, 200)
	checkPage(t, res, "Preview results", "2010", "Power", "Salary", "Pay", "Blank input cells", "Category mapping and monthly values")
	var runs, years, actuals int
	if err := db.QueryRow("SELECT count(*) FROM migration_runs").Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM financial_years").Scan(&years); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM monthly_actual").Scan(&actuals); err != nil {
		t.Fatal(err)
	}
	if runs != 0 || years != 0 || actuals != 0 {
		t.Fatalf("preview wrote data: runs=%d years=%d actuals=%d", runs, years, actuals)
	}
	bad, contentType := migrationForm(t, "wrong-token", "2010", nil, syntheticMigrationWorkbook(t))
	migrationRequest(t, h, session, bad, contentType, 403)
	wrongYear, contentType := migrationForm(t, token, "2011", nil, syntheticMigrationWorkbook(t))
	checkPage(t, migrationRequest(t, h, session, wrongYear, contentType, 422), "confirm 2010")
}

func migrationForm(t *testing.T, token, year string, mappings map[int]string, workbook []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("csrf", token)
	_ = form.WriteField("year", year)
	for row, id := range mappings {
		_ = form.WriteField("map_"+strconv.Itoa(row), id)
	}
	file, err := form.CreateFormFile("workbook", "synthetic.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(workbook); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, form.FormDataContentType()
}

func migrationRequest(t *testing.T, h http.Handler, session *http.Cookie, body *bytes.Buffer, contentType string, status int) *http.Response {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, origin+"/migration/preview", body)
	r.Header.Set("Content-Type", contentType)
	r.Header.Set("Origin", origin)
	r.AddCookie(session)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		data, _ := io.ReadAll(w.Body)
		t.Fatalf("migration preview returned %d, want %d: %s", w.Code, status, data)
	}
	return w.Result()
}

func syntheticMigrationWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	if err := f.SetSheetName("Sheet1", "Budget 10"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Actual 10", "Variation 10", "Visa Worksheet", "Bank Worksheet"} {
		if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, sheet := range []string{"Budget 10", "Actual 10", "Variation 10"} {
		if err := f.SetCellValue(sheet, "A2", "Power"); err != nil {
			t.Fatal(err)
		}
		if err := f.SetCellValue(sheet, "A37", "Salary"); err != nil {
			t.Fatal(err)
		}
	}
	var workbook bytes.Buffer
	if err := f.Write(&workbook); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return workbook.Bytes()
}

func TestMigrationPreviewRejectsInvalidWorkbookAndRequiresCSRF(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	token := migrationCSRF(t, request(t, h, "/migration", session, nil, 200))
	bad, contentType := migrationForm(t, token, "2010", nil, []byte("not an Excel workbook"))
	checkPage(t, migrationRequest(t, h, session, bad, contentType, 422), "workbook is invalid")
	request(t, h, "/migration/preview", session, url.Values{"csrf": {token}, "year": {"2010"}}, 400)
}

func migrationCSRF(t *testing.T, response *http.Response) string {
	t.Helper()
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`action="/migration/preview" method="post"[^>]*>\s*<input type="hidden" name="csrf" value="([0-9a-f]+)"`)
	match := re.FindSubmatch(data)
	if len(match) != 2 {
		t.Fatal("missing migration CSRF token")
	}
	return string(match[1])
}
