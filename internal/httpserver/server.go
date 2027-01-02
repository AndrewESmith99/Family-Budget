// Package httpserver serves the private Family Budget interface.
package httpserver

import (
	"crypto/hmac"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/AndrewESmith99/Family-Budget/internal/auth"
	"github.com/AndrewESmith99/Family-Budget/internal/migration"
)

//go:embed account.html
var accountHTML string

//go:embed account.css
var accountCSS string

var account = template.Must(template.New("account").Parse(accountHTML))

type server struct {
	db                           *sql.DB
	auth                         *auth.Service
	env, origin, cookie, dataDir string
}

// New requires a trusted external HTTPS origin and a per-environment secret.
func New(db *sql.DB, env, origin, secret string) (http.Handler, error) {
	return NewWithDataDir(db, env, origin, secret, "")
}

// NewWithDataDir enables protected preservation of imported source workbooks.
func NewWithDataDir(db *sql.DB, env, origin, secret, dataDir string) (http.Handler, error) {
	if env != "TEST" && env != "LIVE" {
		return nil, errors.New("invalid environment")
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || origin != "https://"+u.Host {
		return nil, errors.New("FAMILY_BUDGET_ORIGIN must be an HTTPS origin without a path")
	}
	key, err := hex.DecodeString(secret)
	if err != nil || len(key) != 32 || [32]byte(key) == [32]byte{} {
		return nil, errors.New("FAMILY_BUDGET_SESSION_KEY must be 32 random bytes encoded as hex")
	}
	if dataDir != "" && (!filepath.IsAbs(dataDir) || filepath.Clean(dataDir) != dataDir) {
		return nil, errors.New("invalid environment data directory")
	}
	return &server{db: db, auth: auth.New(db, [32]byte(key)), env: env, origin: origin, cookie: "__Host-family-budget-" + env, dataDir: dataDir}, nil
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Retain the origin for same-site form submissions while keeping it private elsewhere.
	w.Header().Set("Referrer-Policy", "same-origin")

	// Only a loopback reverse proxy may attest to the external HTTPS connection.
	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	proxied := net.ParseIP(peer).IsLoopback() && r.Header.Get("X-Forwarded-Proto") == "https"
	if "https://"+r.Host != s.origin || (r.TLS == nil && !proxied) {
		s.reject(w, http.StatusForbidden)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/account.css" {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write([]byte(accountCSS))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		s.reject(w, http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/login" {
		s.login(w, r)
		return
	}
	if r.URL.Path == "/test/reset" {
		s.reject(w, http.StatusNotFound)
		return
	}

	// Every other route requires an active session, including future budget pages.
	token := cookieValue(r, s.cookie)
	name, err := s.auth.User(r.Context(), token)
	if errors.Is(err, auth.ErrSession) {
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		} else {
			s.reject(w, http.StatusUnauthorized)
		}
		return
	}
	if err != nil {
		s.reject(w, http.StatusInternalServerError)
		return
	}
	if r.Method == http.MethodPost {
		if r.URL.Path == "/migration/preview" || r.URL.Path == "/migration/commit" {
			defer func() {
				if r.MultipartForm != nil {
					_ = r.MultipartForm.RemoveAll()
				}
			}()
		}
		if !s.validForm(w, r, token) {
			return
		}
	}
	if r.Method == http.MethodGet && r.URL.Path == "/migration" || r.Method == http.MethodPost && (r.URL.Path == "/migration/preview" || r.URL.Path == "/migration/commit") {
		s.migration(w, r, token)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/test/sample" {
		if s.env != "TEST" {
			s.reject(w, http.StatusNotFound)
			return
		}
		s.testSample(w, r)
		return
	}
	if r.URL.Path == "/rollover" {
		s.rollover(w, r, token)
		return
	}
	if year, ok := variationYear(r.URL.Path); ok {
		s.variation(w, r, token, year)
		return
	}
	if year, ok := budgetYear(r.URL.Path); ok {
		s.originalBudget(w, r, token, year)
		return
	}
	if year, ok := actualPeriod(r.URL.Path); ok {
		s.actual(w, r, token, year)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /", "GET /years", "POST /years", "GET /categories", "POST /categories":
		s.setup(w, r, token)
	case "GET /settings":
		s.render(w, name, token, http.StatusOK, "")
	case "POST /logout":
		s.finishSession(w, r, s.auth.Logout(r.Context(), token))
	case "POST /settings":
		if r.PostForm.Get("new") != r.PostForm.Get("confirm") {
			s.render(w, name, token, http.StatusUnprocessableEntity, "The new passwords do not match.")
			return
		}
		err := s.auth.ChangePassword(r.Context(), token, r.PostForm.Get("current"), r.PostForm.Get("new"))
		if errors.Is(err, auth.ErrCredentials) || errors.Is(err, auth.ErrPassword) {
			s.render(w, name, token, http.StatusUnprocessableEntity, err.Error())
			return
		}
		s.finishSession(w, r, err)
	default:
		s.reject(w, http.StatusNotFound)
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	nonceName := s.cookie + "-login"
	nonce := cookieValue(r, nonceName)
	if r.Method == http.MethodGet {
		if nonce == "" {
			nonce = auth.RandomToken()
		}
		setCookie(w, nonceName, nonce, 600)
		s.render(w, "", nonce, http.StatusOK, "")
		return
	}
	if !s.validForm(w, r, nonce) {
		return
	}
	token, err := s.auth.Login(r.Context(), r.PostForm.Get("username"), r.PostForm.Get("password"))
	if errors.Is(err, auth.ErrCredentials) {
		s.render(w, "", nonce, http.StatusUnauthorized, "Incorrect username or password.")
		return
	}
	if err != nil {
		s.authError(w, err)
		return
	}
	setCookie(w, nonceName, "", -1)
	setCookie(w, s.cookie, token, int(auth.SessionLifetime.Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) finishSession(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		s.authError(w, err)
		return
	}
	setCookie(w, s.cookie, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *server) authError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrLimited):
		w.Header().Set("Retry-After", "60")
		s.reject(w, http.StatusTooManyRequests)
	case errors.Is(err, auth.ErrSession):
		s.reject(w, http.StatusUnauthorized)
	default:
		s.reject(w, http.StatusInternalServerError)
	}
}

func (s *server) validForm(w http.ResponseWriter, r *http.Request, token string) bool {
	origin := r.Header.Get("Origin")
	if token == "" || (origin != "" && origin != s.origin) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		s.reject(w, http.StatusForbidden)
		return false
	}
	limit := int64(16 << 10)
	if _, ok := budgetYear(r.URL.Path); ok {
		// A full year submits twelve fields per leaf, including explicit zeros.
		limit = 512 << 10
	}
	if r.URL.Path == "/migration/preview" || r.URL.Path == "/migration/commit" {
		limit = migration.MaxWorkbookBytes + (1 << 20)
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	var err error
	if r.URL.Path == "/migration/preview" || r.URL.Path == "/migration/commit" {
		err = r.ParseMultipartForm(1 << 20)
	} else {
		err = r.ParseForm()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.reject(w, http.StatusRequestEntityTooLarge)
			return false
		}
		s.reject(w, http.StatusBadRequest)
		return false
	}
	expected := s.auth.FormToken(r.URL.Path, token)
	if !hmac.Equal([]byte(r.PostForm.Get("csrf")), []byte(expected)) {
		s.reject(w, http.StatusForbidden)
		return false
	}
	return true
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil || len(c.Value) != 64 {
		return ""
	}
	return c.Value
}

func setCookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (s *server) render(w http.ResponseWriter, name, token string, status int, message string) {
	data := struct{ Env, Name, Message, Login, Settings, Logout string }{
		s.env, name, message, s.auth.FormToken("/login", token),
		s.auth.FormToken("/settings", token), s.auth.FormToken("/logout", token),
	}
	s.writePage(w, account, status, data)
}

func (s *server) writePage(w http.ResponseWriter, view *template.Template, status int, data any) {
	var page strings.Builder
	if err := view.Execute(&page, data); err != nil {
		s.reject(w, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(page.String()))
}

func (s *server) reject(w http.ResponseWriter, status int) {
	http.Error(w, "Family Budget "+s.env+" — "+http.StatusText(status), status)
}
