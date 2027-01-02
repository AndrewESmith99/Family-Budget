package httpserver

import (
	_ "embed"
	"errors"
	"html/template"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/migration"
)

//go:embed migration.html
var migrationHTML string

var migrationView = template.Must(template.New("migration").Funcs(template.FuncMap{
	"cellValue": func(cell migration.Cell) string {
		if !cell.Present {
			return "—"
		}
		if cell.Invalid != "" {
			return cell.Raw
		}
		return cell.Cents.AUD()
	},
}).Parse(navigationHTML + migrationHTML))

type migrationMonth struct {
	Name                 string
	Budget, Actual, Diff migration.Cell
}

type migrationRow struct {
	migration.CategoryRow
	Candidates []categories.Category
	Months     []migrationMonth
}

type migrationPage struct {
	Env, Active, Logout, CSRF, CommitCSRF, Filename, Message string
	Year                                                     int
	HasPreview                                               bool
	Preview                                                  migration.Preview
	Rows                                                     []migrationRow
	source                                                   []byte
}

func (s *server) migration(w http.ResponseWriter, r *http.Request, token string) {
	p := migrationPage{Env: s.env, Active: "migration", Logout: s.auth.FormToken("/logout", token), CSRF: s.auth.FormToken("/migration/preview", token), CommitCSRF: s.auth.FormToken("/migration/commit", token), Year: 2010}
	if r.URL.Query().Get("status") == "imported" {
		p.Message = "Import completed. The source workbook is preserved in protected storage."
	}
	if r.Method == http.MethodPost {
		var err error
		p, err = s.previewWorkbook(r, token)
		if err != nil {
			p.Env, p.Active = s.env, "migration"
			p.Logout, p.CSRF = s.auth.FormToken("/logout", token), s.auth.FormToken("/migration/preview", token)
			p.CommitCSRF = s.auth.FormToken("/migration/commit", token)
			p.Year = 2010
			p.Message = err.Error()
			s.writePage(w, migrationView, http.StatusUnprocessableEntity, p)
			return
		}
		if r.URL.Path == "/migration/commit" {
			if r.PostForm.Get("expected_hash") != p.Preview.SHA256 {
				p.Message = "The workbook changed after preview; review the current file before importing."
				s.writePage(w, migrationView, http.StatusUnprocessableEntity, p)
				return
			}
			_, err = migration.Commit(r.Context(), s.db, s.dataDir, p.Filename, p.source, p.Preview, r.PostForm.Get("reviewed") == "yes")
			if err != nil {
				p.Message = err.Error()
				s.writePage(w, migrationView, http.StatusUnprocessableEntity, p)
				return
			}
			http.Redirect(w, r, "/migration?status=imported", http.StatusSeeOther)
			return
		}
	}
	s.writePage(w, migrationView, http.StatusOK, p)
}

func (s *server) previewWorkbook(r *http.Request, token string) (migrationPage, error) {
	page := migrationPage{Env: s.env, Active: "migration", Logout: s.auth.FormToken("/logout", token), CSRF: s.auth.FormToken("/migration/preview", token), CommitCSRF: s.auth.FormToken("/migration/commit", token)}
	if len(r.PostForm["year"]) != 1 || r.PostForm.Get("year") != "2010" {
		return page, errors.New("confirm 2010 for the Budget 10 and Actual 10 worksheets")
	}
	page.Year = 2010
	files := r.MultipartForm.File["workbook"]
	if len(files) != 1 || files[0].Size <= 0 || files[0].Size > migration.MaxWorkbookBytes || !strings.EqualFold(filepath.Ext(files[0].Filename), ".xlsx") {
		return page, errors.New("choose one .xlsx workbook up to 20 MiB")
	}
	file, err := files[0].Open()
	if err != nil {
		return page, errors.New("could not read the uploaded workbook")
	}
	data, readErr := io.ReadAll(io.LimitReader(file, migration.MaxWorkbookBytes+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || len(data) > migration.MaxWorkbookBytes {
		return page, errors.New("could not read the uploaded workbook")
	}
	items, err := categories.List(r.Context(), s.db)
	if err != nil {
		return page, errors.New("could not load active categories")
	}
	mapping := make(map[int]int64)
	for key, values := range r.PostForm {
		if !strings.HasPrefix(key, "map_") {
			if key != "csrf" && key != "year" && key != "workbook" && key != "expected_hash" && key != "reviewed" {
				return page, errors.New("unexpected migration preview field")
			}
			continue
		}
		row, rowErr := strconv.Atoi(strings.TrimPrefix(key, "map_"))
		if rowErr != nil || len(values) != 1 {
			return page, errors.New("invalid category mapping")
		}
		if values[0] == "" {
			continue
		}
		id, idErr := strconv.ParseInt(values[0], 10, 64)
		if idErr != nil || id <= 0 {
			return page, errors.New("invalid category mapping")
		}
		mapping[row] = id
	}
	preview, err := migration.Analyze(data, items, mapping)
	if err != nil {
		return page, errors.New("workbook is invalid or does not match the approved Budget 10 template")
	}
	page.HasPreview, page.Preview = true, preview
	page.source = data
	page.Filename = filepath.Base(strings.ReplaceAll(files[0].Filename, "\\", "/"))
	for _, source := range preview.Rows {
		row := migrationRow{CategoryRow: source}
		for _, candidate := range items {
			if candidate.Kind == source.Kind && candidate.Leaf && candidate.ArchivedAt == "" {
				row.Candidates = append(row.Candidates, candidate)
			}
		}
		for month, name := range monthNames {
			row.Months = append(row.Months, migrationMonth{Name: name, Budget: source.Budget[month], Actual: source.Actual[month], Diff: source.Variation[month]})
		}
		page.Rows = append(page.Rows, row)
	}
	return page, nil
}
