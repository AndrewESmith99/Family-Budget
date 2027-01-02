package httpserver

import (
	"database/sql"
	_ "embed"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/AndrewESmith99/Family-Budget/internal/budget"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

//go:embed variation.html
var variationHTML string

var variationView = template.Must(template.New("variation").Funcs(template.FuncMap{
	"aud": func(amount finance.Cents) string { return amount.AUD() },
}).Parse(navigationHTML + variationHTML))

func variationYear(path string) (int, bool) {
	raw, ok := strings.CutPrefix(path, "/years/")
	if !ok {
		return 0, false
	}
	raw, ok = strings.CutSuffix(raw, "/variation")
	if !ok || len(raw) != 4 {
		return 0, false
	}
	year, err := strconv.Atoi(raw)
	return year, err == nil && finance.ValidYear(year)
}

type variationPage struct {
	Env, Active, Logout string
	Summary             budget.Summary
	Versions            []budget.VersionInfo
	Months              [12]string
}

func (s *server) variation(w http.ResponseWriter, r *http.Request, token string, year int) {
	revision := 0
	if raw := r.URL.Query().Get("revision"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			s.reject(w, http.StatusNotFound)
			return
		}
		revision = parsed
	}
	versions, err := budget.Versions(r.Context(), s.db, year)
	if errors.Is(err, sql.ErrNoRows) {
		s.reject(w, http.StatusNotFound)
		return
	}
	if err != nil {
		s.reject(w, http.StatusInternalServerError)
		return
	}
	published := false
	for _, version := range versions {
		published = published || (version.Revision == revision && version.Published)
	}
	if !published {
		s.reject(w, http.StatusNotFound)
		return
	}
	summary, err := budget.AnnualSummary(r.Context(), s.db, year, revision)
	if err != nil {
		if errors.Is(err, budget.ErrNoPublished) {
			s.reject(w, http.StatusNotFound)
		} else {
			s.reject(w, http.StatusInternalServerError)
		}
		return
	}
	versions = publishedVersions(versions)
	p := variationPage{Env: s.env, Active: "variation", Logout: s.auth.FormToken("/logout", token), Summary: summary, Versions: versions, Months: monthNames}
	s.writePage(w, variationView, http.StatusOK, p)
}

func publishedVersions(versions []budget.VersionInfo) []budget.VersionInfo {
	result := make([]budget.VersionInfo, 0, len(versions))
	for _, version := range versions {
		if version.Published {
			result = append(result, version)
		}
	}
	return result
}
