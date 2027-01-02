package httpserver

import (
	_ "embed"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

//go:embed rollover.html
var rolloverHTML string

var rolloverView = template.Must(template.New("rollover").Funcs(template.FuncMap{
	"sourceKey": func(year, revision int) string { return strconv.Itoa(year) + ":" + strconv.Itoa(revision) },
}).Parse(navigationHTML + rolloverHTML))

type rolloverPage struct {
	Env, Active, Logout, CSRF, Source, Target, Mode, Percent, Message, Token string
	Income, Expenses                                                         string
	Sources                                                                  []budget.VersionInfo
	Preview                                                                  *budget.Grid
	Rows                                                                     int
}

func (s *server) rollover(w http.ResponseWriter, r *http.Request, session string) {
	p := rolloverPage{Env: s.env, Active: "rollover", Logout: s.auth.FormToken("/logout", session), CSRF: s.auth.FormToken("/rollover", session), Mode: string(budget.Unchanged)}
	years, err := budget.Years(r.Context(), s.db)
	if err != nil {
		s.reject(w, http.StatusInternalServerError)
		return
	}
	for _, year := range years {
		versions, e := budget.Versions(r.Context(), s.db, year)
		if e != nil {
			s.reject(w, http.StatusInternalServerError)
			return
		}
		for _, v := range versions {
			if v.Published {
				p.Sources = append(p.Sources, v)
			}
		}
	}
	if len(p.Sources) > 0 {
		p.Source = strconv.Itoa(p.Sources[0].Year) + ":" + strconv.Itoa(p.Sources[0].Revision)
		p.Target = strconv.Itoa(p.Sources[0].Year + 1)
	}
	if r.Method == http.MethodPost {
		p.Source = r.PostForm.Get("source")
		p.Target = r.PostForm.Get("target")
		p.Mode = r.PostForm.Get("mode")
		p.Percent = r.PostForm.Get("percent")
		wantFields := 6
		if r.PostForm.Get("action") == "confirm" {
			wantFields = 7
		}
		if len(r.PostForm) != wantFields || (r.PostForm.Get("action") != "preview" && r.PostForm.Get("action") != "confirm") {
			p.Message = "Complete each rollover field and try again."
		} else {
			pair := strings.Split(p.Source, ":")
			target, te := strconv.Atoi(p.Target)
			if len(pair) != 2 {
				p.Message = "Choose a published source."
			} else {
				sy, se := strconv.Atoi(pair[0])
				sr, re := strconv.Atoi(pair[1])
				if te != nil || se != nil || re != nil {
					p.Message = "Choose valid calendar years."
				} else {
					preview, e := budget.PreviewRollover(r.Context(), s.db, sy, sr, target, budget.RolloverMode(p.Mode), p.Percent)
					if e != nil {
						p.Message = e.Error()
					} else if r.PostForm.Get("action") == "confirm" {
						if e = budget.Rollover(r.Context(), s.db, preview); e != nil {
							p.Message = e.Error()
						} else {
							http.Redirect(w, r, "/years?year="+p.Target, http.StatusSeeOther)
							return
						}
					} else {
						grid, e := budget.PreviewGrid(r.Context(), s.db, preview)
						if e != nil {
							p.Message = e.Error()
						} else {
							grid.Year = target
							grid.Income.Annual, _ = finance.Sum(grid.Income.Months[:]...)
							grid.Expenses.Annual, _ = finance.Sum(grid.Expenses.Months[:]...)
							p.Preview = &grid
							p.Income = grid.Income.Annual.AUD()
							p.Expenses = grid.Expenses.Annual.AUD()
							p.Rows = preview.Rows
						}
					}
				}
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := rolloverView.Execute(w, p); err != nil {
		s.reject(w, http.StatusInternalServerError)
		return
	}
}
