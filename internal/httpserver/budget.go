package httpserver

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

//go:embed budget.html
var budgetHTML string

var budgetView = template.Must(template.New("budget").Funcs(template.FuncMap{
	"field": amountField,
}).Parse(navigationHTML + budgetHTML))

var monthNames = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

func budgetYear(path string) (int, bool) {
	raw, ok := strings.CutPrefix(path, "/years/")
	if !ok {
		return 0, false
	}
	raw, ok = strings.CutSuffix(raw, "/budget")
	if !ok || len(raw) != 4 {
		return 0, false
	}
	year, err := strconv.Atoi(raw)
	return year, err == nil && finance.ValidYear(year)
}

type budgetPage struct {
	budget.Grid
	Env, Active, Logout, CSRF, Path string
	Versions                        []budget.VersionInfo
	Review                          bool
	Message, Invalid                string
	Input                           url.Values
	Months                          [12]string
	Totals                          []totalRow
}

type totalRow struct {
	Name string
	budget.Period
}

func amountField(id int64, index int) string {
	return fmt.Sprintf("amount_%d_%d", id, index+1)
}

func (p budgetPage) Value(field string, amount finance.Cents) string {
	if p.Input != nil {
		return p.Input.Get(field)
	}
	return strings.TrimPrefix(amount.AUD(), "$")
}

// Use the server's ordered leaf list for the form shape. Reject unexpected
// keys, repeated fields and missing months before submitting any changes.
func (p *budgetPage) readAmounts() (budget.Values, error) {
	values := make(budget.Values)
	for _, row := range p.Rows {
		if !row.Leaf {
			continue
		}
		for i, month := range p.Months {
			key := amountField(row.ID, i)
			cents, err := finance.ParseAUD(p.Input.Get(key))
			if len(p.Input[key]) != 1 || err != nil || cents < 0 {
				p.Invalid = key
				p.Message = fmt.Sprintf("%s · %s needs one non-negative AUD amount with up to two decimal places. Enter 0 for no budget.", row.Path, month)
				return nil, budget.ErrAmount
			}
			values[row.ID] = append(values[row.ID], cents)
		}
	}
	if len(p.Input) != 3+12*len(values) {
		return nil, budget.ErrIncomplete
	}
	return values, nil
}

func (s *server) submitBudget(r *http.Request, p *budgetPage) error {
	form := r.PostForm
	if len(form["stamp"]) != 1 || form.Get("stamp") != p.Stamp || (p.Published && form.Get("action") != "create") {
		return budget.ErrStale
	}
	if len(form["action"]) != 1 || len(form["csrf"]) != 1 {
		return budget.ErrIncomplete
	}
	switch form.Get("action") {
	case "create":
		if len(form) != 4 || len(form["reason"]) != 1 {
			return budget.ErrIncomplete
		}
		revision, err := budget.Revision(r.Context(), s.db, p.Year, form.Get("reason"))
		if err != nil {
			return err
		}
		p.Revision = revision
		return nil
	case "discard":
		if p.Revision < 1 || p.Published || len(form) != 3 {
			return budget.ErrIncomplete
		}
		return budget.Discard(r.Context(), s.db, p.Year, p.Revision)
	case "save":
		p.Input = form
		values, err := p.readAmounts()
		if err != nil {
			return err
		}
		return budget.SaveRevision(r.Context(), s.db, p.Year, p.Revision, p.Stamp, values)
	case "publish":
		if len(form) != 3 {
			return budget.ErrIncomplete
		}
		return budget.PublishRevision(r.Context(), s.db, p.Year, p.Revision, p.Stamp)
	default:
		return budget.ErrIncomplete
	}
}

func (s *server) originalBudget(w http.ResponseWriter, r *http.Request, token string, year int) {
	revision := 0
	if raw := r.URL.Query().Get("revision"); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 0 {
			s.reject(w, http.StatusNotFound)
			return
		}
		revision = parsed
	}
	grid, err := budget.RevisionGrid(r.Context(), s.db, year, revision)
	if errors.Is(err, sql.ErrNoRows) {
		s.reject(w, http.StatusNotFound)
		return
	}
	if err != nil {
		s.reject(w, http.StatusInternalServerError)
		return
	}
	versions, err := budget.Versions(r.Context(), s.db, year)
	if err != nil {
		s.reject(w, http.StatusInternalServerError)
		return
	}
	p := budgetPage{
		Grid: grid, Versions: versions, Env: s.env, Active: "budget", Path: r.URL.Path, Months: monthNames,
		Logout: s.auth.FormToken("/logout", token), CSRF: s.auth.FormToken(r.URL.Path, token),
		Totals: []totalRow{
			{"Income", grid.Income}, {"Expenses", grid.Expenses}, {"Surplus", grid.Surplus},
			{"Cash-flow reserve (10%)", grid.Reserve}, {"Surplus after reserve", grid.Adjusted},
		},
	}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		err := s.submitBudget(r, &p)
		status = http.StatusUnprocessableEntity
		switch {
		case err == nil:
			target := p.Path
			switch r.PostForm.Get("action") {
			case "save":
				target += "?review=1&revision=" + strconv.Itoa(p.Revision)
			case "create":
				target += "?revision=" + strconv.Itoa(p.Revision)
			case "discard":
				target += "?revision=0"
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		case errors.Is(err, budget.ErrStale), errors.Is(err, budget.ErrPublished), errors.Is(err, budget.ErrDraft):
			status = http.StatusConflict
			p.Input = nil
			p.Message = "The budget or categories changed. This submission was rejected. Reload the budget before continuing."
		case errors.Is(err, budget.ErrReason):
			p.Message = err.Error()
		case errors.Is(err, budget.ErrAmount):
			// readAmounts has identified the first invalid cell.
		case errors.Is(err, budget.ErrIncomplete):
			p.Message = "Check that every active category without children has twelve amounts. No changes were saved."
		case errors.Is(err, finance.ErrOverflow):
			p.Message = "A total exceeds the supported range. Reduce the amounts and try again."
		default:
			s.reject(w, http.StatusInternalServerError)
			return
		}
	} else {
		p.Review = grid.Complete && !grid.Published && r.URL.Query().Get("review") == "1"
	}
	s.writePage(w, budgetView, status, p)
}
