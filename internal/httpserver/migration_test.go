package httpserver

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	return migrationFormWithFields(t, token, year, mappings, workbook, nil)
}

func migrationFormWithFields(t *testing.T, token, year string, mappings map[int]string, workbook []byte, extra map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("csrf", token)
	_ = form.WriteField("year", year)
	for row, id := range mappings {
		_ = form.WriteField("map_"+strconv.Itoa(row), id)
	}
	for key, value := range extra {
		_ = form.WriteField(key, value)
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
	return migrationRequestPath(t, h, session, "/migration/preview", body, contentType, status)
}

func migrationRequestPath(t *testing.T, h http.Handler, session *http.Cookie, path string, body *bytes.Buffer, contentType string, status int) *http.Response {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, origin+path, body)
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

func TestMigrationCommitPublishesReviewedImportAndBlocksDuplicate(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	db := h.(*server).db
	for _, category := range []categories.Category{{Name: "Power", Kind: finance.Expense}, {Name: "Pay", Kind: finance.Income}} {
		if err := categories.Save(t.Context(), db, category); err != nil {
			t.Fatal(err)
		}
	}
	workbook := completeSyntheticMigrationWorkbook(t)
	digest := sha256.Sum256(workbook)
	hash := hex.EncodeToString(digest[:])
	previewToken := migrationCSRF(t, request(t, h, "/migration", session, nil, 200))
	form, contentType := migrationForm(t, previewToken, "2010", map[int]string{37: "2"}, workbook)
	previewResponse := migrationRequest(t, h, session, form, contentType, 200)
	commitToken := migrationActionCSRF(t, previewResponse, "/migration/commit")
	form, contentType = migrationFormWithFields(t, commitToken, "2010", map[int]string{37: "2"}, workbook, map[string]string{"expected_hash": hash})
	response := migrationRequestPath(t, h, session, "/migration/commit", form, contentType, 303)
	if response.Header.Get("Location") != "/migration?status=imported" {
		t.Fatalf("unexpected import redirect %q", response.Header.Get("Location"))
	}
	var runs, published, actuals, sources int
	for query, target := range map[string]*int{
		"SELECT count(*) FROM migration_runs WHERE status='committed'":                               &runs,
		"SELECT count(*) FROM budget_versions WHERE year=2010 AND revision=0 AND status='published'": &published,
		"SELECT count(*) FROM historical_actuals WHERE year=2010":                                    &actuals,
		"SELECT count(*) FROM actual_source WHERE year=2010 AND mode='historical'":                   &sources,
	} {
		if err := db.QueryRow(query).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if runs != 1 || published != 1 || actuals != 24 || sources != 24 {
		t.Fatalf("incomplete import: runs=%d published=%d actuals=%d sources=%d", runs, published, actuals, sources)
	}
	form, contentType = migrationFormWithFields(t, commitToken, "2010", map[int]string{37: "2"}, workbook, map[string]string{"expected_hash": hash})
	checkPage(t, migrationRequestPath(t, h, session, "/migration/commit", form, contentType, 422), "already been imported")
}

func completeSyntheticMigrationWorkbook(t *testing.T) []byte {
	t.Helper()
	base := syntheticMigrationWorkbook(t)
	f, err := excelize.OpenReader(bytes.NewReader(base))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		num  int
		name string
	}{{2, "Power"}, {37, "Salary"}} {
		for month, col := 2, 0; month <= 13; month, col = month+1, col+1 {
			cell := columnNameForTest(month) + strconv.Itoa(row.num)
			for _, sheet := range []string{"Budget 10", "Actual 10"} {
				if err := f.SetCellValue(sheet, cell, "10.00"); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.SetCellValue("Variation 10", cell, "0.00"); err != nil {
				t.Fatal(err)
			}
			if col == 11 {
				for _, sheet := range []string{"Budget 10", "Actual 10"} {
					if err := f.SetCellValue(sheet, "N"+strconv.Itoa(row.num), "120.00"); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	var result bytes.Buffer
	if err := f.Write(&result); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return result.Bytes()
}

func columnNameForTest(column int) string { return string(rune('A' + column - 1)) }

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

func migrationActionCSRF(t *testing.T, response *http.Response, action string) string {
	t.Helper()
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`action="` + regexp.QuoteMeta(action) + `" method="post"[^>]*>\s*<input type="hidden" name="csrf" value="([0-9a-f]+)"`)
	match := re.FindSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("missing token for %s", action)
	}
	return string(match[1])
}
