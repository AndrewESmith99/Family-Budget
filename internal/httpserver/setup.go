package httpserver

import (
	_ "embed"
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
	"github.com/AndrewESmith99/Family-Budget/internal/samples"
)

//go:embed setup.html
var setupHTML string

//go:embed navigation.html
var navigationHTML string

var setupView = template.Must(template.New("setup").Parse(navigationHTML + setupHTML))

type setupPage struct {
	Env, Logout, YearsToken, CategoriesToken, SampleToken string
	Active                                                string
	YearInput                                             string
	Starter                                               bool
	Years                                                 []int
	Selected                                              int
	Leaves                                                int
	Items                                                 []categories.Category
	Editor                                                categories.Category
	Original                                              categories.Category
	SeparateFrom                                          string
	Message                                               string
}

func (s *server) setup(w http.ResponseWriter, r *http.Request, token string) {
	p := setupPage{
		Env: s.env, Logout: s.auth.FormToken("/logout", token),
		YearsToken: s.auth.FormToken("/years", token), CategoriesToken: s.auth.FormToken("/categories", token),
		SampleToken: s.auth.FormToken("/test/sample", token),
		Active:      "years",
		Starter:     true,
		Editor:      categories.Category{Kind: finance.Expense, Order: 10},
	}
	if r.URL.Path == "/categories" {
		p.Active = "categories"
	}
	if r.URL.Query().Get("sample") == "loaded" {
		p.Message = "Synthetic TEST sample loaded for 2027."
	}
	ctx := r.Context()
	status := http.StatusOK
	if r.Method == http.MethodPost {
		var err error
		redirect := "/categories"
		if p.Active == "categories" {
			err = s.saveCategory(r, &p.Editor)
		} else {
			p.YearInput = r.PostForm.Get("year")
			p.Starter = r.PostForm.Get("starter") == "yes"
			year, parseErr := strconv.Atoi(p.YearInput)
			if parseErr != nil || len(p.YearInput) != 4 {
				err = budget.ErrYear
			} else {
				err = budget.CreateYear(ctx, s.db, year, p.Starter)
				redirect = "/years?year=" + strconv.Itoa(year)
			}
		}
		if err == nil {
			http.Redirect(w, r, redirect, http.StatusSeeOther)
			return
		}
		var validation categories.ValidationError
		if !errors.As(err, &validation) && !errors.Is(err, budget.ErrYear) && !errors.Is(err, budget.ErrDuplicateYear) {
			s.reject(w, http.StatusInternalServerError)
			return
		}
		status = http.StatusUnprocessableEntity
		p.Message = err.Error()
	}

	var err error
	p.Items, err = categories.List(ctx, s.db)
	if err != nil {
		s.reject(w, http.StatusInternalServerError)
		return
	}
	if p.Active == "categories" {
		if !p.prepareEditor(r) {
			s.reject(w, http.StatusNotFound)
			return
		}
	} else {
		for _, item := range p.Items {
			if item.CheckLeaf() == nil {
				p.Leaves++
			}
		}
		p.Years, err = budget.Years(ctx, s.db)
		if err != nil {
			s.reject(w, http.StatusInternalServerError)
			return
		}
		if requested := r.URL.Query().Get("year"); requested != "" {
			p.Selected, err = strconv.Atoi(requested)
			if err != nil || !slices.Contains(p.Years, p.Selected) {
				s.reject(w, http.StatusNotFound)
				return
			}
		} else if len(p.Years) > 0 {
			p.Selected = p.Years[0]
		}
	}
	s.writePage(w, setupView, status, p)
}

func (s *server) testSample(w http.ResponseWriter, r *http.Request) {
	if err := samples.Load(r.Context(), s.db); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, samples.ErrExistingData) {
			status = http.StatusUnprocessableEntity
		}
		http.Error(w, err.Error(), status)
		return
	}
	http.Redirect(w, r, "/?sample=loaded", http.StatusSeeOther)
}

// prepareEditor keeps the stored category separate from any unsaved edits.
// The archive confirmation always refers to the stored name and path.
func (p *setupPage) prepareEditor(r *http.Request) bool {
	query := r.URL.Query()
	id, separate := query.Get("edit"), query.Get("separate")
	if r.Method == http.MethodPost {
		id, separate = r.PostForm.Get("id"), ""
		if id == "0" {
			return true
		}
	} else if separate != "" {
		id = separate
	}
	if id == "" {
		return true
	}
	for _, item := range p.Items {
		if item.ArchivedAt != "" || strconv.FormatInt(item.ID, 10) != id {
			continue
		}
		p.Original = item
		if separate != "" {
			p.SeparateFrom = item.Path
			p.Editor = categories.Category{Kind: item.Kind, ParentID: item.ParentID, Order: item.Order}
		} else if p.Editor.ID == 0 {
			p.Editor = item
		}
		return true
	}
	return false
}

func (s *server) saveCategory(r *http.Request, editor *categories.Category) error {
	form := r.PostForm
	id, err := strconv.ParseInt(form.Get("id"), 10, 64)
	if err != nil || id < 0 {
		return categories.ErrMissing
	}
	switch form.Get("action") {
	case "archive":
		if id == 0 {
			return categories.ErrMissing
		}
		return categories.Archive(r.Context(), s.db, id)
	case "save":
		parent, err := strconv.ParseInt(form.Get("parent"), 10, 64)
		if err != nil || parent < 0 {
			return categories.ErrMissing
		}
		order, err := strconv.Atoi(form.Get("order"))
		if err != nil {
			return categories.ValidationError("Enter a whole number for display order.")
		}
		*editor = categories.Category{ID: id, Name: form.Get("name"), Kind: finance.Kind(form.Get("kind")), ParentID: parent, Order: order}
		return categories.Save(r.Context(), s.db, *editor)
	default:
		return categories.ValidationError("Choose a category action.")
	}
}
