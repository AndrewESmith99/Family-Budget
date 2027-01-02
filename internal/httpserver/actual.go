package httpserver

import (
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/AndrewESmith99/Family-Budget/internal/actuals"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

//go:embed actual.html
var actualHTML string

var actualView = template.Must(template.New("actual").Funcs(template.FuncMap{
	"money": func(c finance.Cents) string { return c.AUD() },
	"add":   func(a, b int) int { return a + b },
}).Parse(navigationHTML + actualHTML))

type actualPage struct {
	Env, Active, Logout, CSRF, Message, Path string
	Year, Month                              int
	MonthNames                               []string
	Rows                                     []actualRow
}
type actualRow struct {
	Category   categories.Category
	Entries    []actuals.Entry
	Total      finance.Cents
	Historical bool
	Switch     actuals.SourcePreview
}

func actualPeriod(path string) (int, bool) {
	raw, ok := strings.CutPrefix(path, "/years/")
	if !ok {
		return 0, false
	}
	raw, ok = strings.CutSuffix(raw, "/actual")
	if !ok || len(raw) != 4 {
		return 0, false
	}
	y, e := strconv.Atoi(raw)
	return y, e == nil && finance.ValidYear(y)
}

func (s *server) actual(w http.ResponseWriter, r *http.Request, session string, year int) {
	month := 1
	if raw := r.URL.Query().Get("month"); raw != "" {
		m, e := strconv.Atoi(raw)
		if e != nil || m < 1 || m > 12 {
			s.reject(w, 404)
			return
		}
		month = m
	}
	p := actualPage{Env: s.env, Active: "actual", Logout: s.auth.FormToken("/logout", session), CSRF: s.auth.FormToken(r.URL.Path, session), Path: r.URL.Path, Year: year, Month: month, MonthNames: monthNames[:]}
	cats, err := categories.List(r.Context(), s.db)
	if err != nil {
		s.reject(w, 500)
		return
	}
	if r.Method == http.MethodPost {
		action := r.PostForm.Get("action")
		id, _ := strconv.ParseInt(r.PostForm.Get("id"), 10, 64)
		switch action {
		case "create":
			cat, _ := strconv.ParseInt(r.PostForm.Get("category"), 10, 64)
			amount, e := finance.ParseAUD(r.PostForm.Get("amount"))
			if e == nil {
				_, e = actuals.Create(r.Context(), s.db, actuals.Cell{Year: year, Month: month, CategoryID: cat}, r.PostForm.Get("date"), amount, r.PostForm.Get("description"), r.PostForm.Get("reason"))
			}
			err = e
		case "switch-to-manual":
			category, e := strconv.ParseInt(r.PostForm.Get("category"), 10, 64)
			historical, historicalErr := strconv.ParseInt(r.PostForm.Get("historical_cents"), 10, 64)
			manual, manualErr := strconv.ParseInt(r.PostForm.Get("manual_cents"), 10, 64)
			if e != nil || historicalErr != nil || manualErr != nil {
				err = actuals.ErrEntry
			} else {
				err = actuals.SwitchToManual(r.Context(), s.db, actuals.Cell{Year: year, Month: month, CategoryID: category}, actuals.SourcePreview{Historical: finance.Cents(historical), Manual: finance.Cents(manual)}, r.PostForm.Get("reason"))
			}
		case "edit":
			amount, e := finance.ParseAUD(r.PostForm.Get("amount"))
			if e == nil {
				err = actuals.Edit(r.Context(), s.db, id, r.PostForm.Get("date"), amount, r.PostForm.Get("description"), r.PostForm.Get("reason"))
			} else {
				err = e
			}
		case "delete":
			err = actuals.Delete(r.Context(), s.db, id, r.PostForm.Get("reason"))
		case "restore":
			err = actuals.Restore(r.Context(), s.db, id, r.PostForm.Get("reason"))
		default:
			err = actuals.ErrEntry
		}
		if err == nil {
			http.Redirect(w, r, fmt.Sprintf("%s?month=%d", r.URL.Path, month), http.StatusSeeOther)
			return
		}
		p.Message = err.Error()
	}
	for _, cat := range cats {
		if !cat.Leaf {
			continue
		}
		row := actualRow{Category: cat}
		row.Entries, err = actuals.Entries(r.Context(), s.db, actuals.Cell{Year: year, Month: month, CategoryID: cat.ID})
		if err != nil {
			s.reject(w, 500)
			return
		}
		row.Total, err = actuals.Total(r.Context(), s.db, actuals.Cell{Year: year, Month: month, CategoryID: cat.ID})
		if err != nil {
			s.reject(w, 500)
			return
		}
		var mode string
		e := s.db.QueryRowContext(r.Context(), "SELECT mode FROM actual_source WHERE year=? AND month=? AND category_id=?", year, month, cat.ID).Scan(&mode)
		row.Historical = e == nil && mode == "historical"
		if row.Historical {
			row.Switch, err = actuals.PreviewManualSwitch(r.Context(), s.db, actuals.Cell{Year: year, Month: month, CategoryID: cat.ID})
			if err != nil {
				s.reject(w, 500)
				return
			}
		}
		p.Rows = append(p.Rows, row)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := actualView.Execute(w, p); err != nil {
		s.reject(w, 500)
	}
}
