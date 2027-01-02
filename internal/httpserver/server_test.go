package httpserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/auth"
	"github.com/AndrewESmith99/Family-Budget/internal/database"
)

const origin = "https://test.example"

func newHandler(t *testing.T) (http.Handler, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.db")
	if err := database.Migrate(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	password := auth.RandomToken()
	if err := auth.CreateAdmin(t.Context(), db, "tester", password); err != nil {
		t.Fatal(err)
	}
	h, err := NewWithDataDir(db, "TEST", origin, auth.RandomToken(), filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	return h, password
}

func request(t *testing.T, h http.Handler, path string, cookie *http.Cookie, form url.Values, status int) *http.Response {
	t.Helper()
	method := http.MethodGet
	if form != nil {
		method = http.MethodPost
	}
	r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", origin)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s returned %d, want %d and no-store: %s", method, path, w.Code, status, w.Body.String())
	}
	return w.Result()
}

func activeCookie(t *testing.T, res *http.Response) *http.Cookie {
	t.Helper()
	for _, c := range res.Cookies() {
		if c.MaxAge > 0 {
			if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode ||
				c.Domain != "" || c.Path != "/" || !strings.HasPrefix(c.Name, "__Host-") {
				t.Fatal("missing cookie protections")
			}
			return c
		}
	}
	t.Fatal("expected an active cookie")
	return nil
}

func csrf(t *testing.T, res *http.Response, action string) string {
	t.Helper()
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || !strings.Contains(string(body), "<strong>TEST</strong>") {
		t.Fatal("missing TEST banner")
	}
	re := regexp.MustCompile(`action="` + regexp.QuoteMeta(action) + `" method="post">\s*<input type="hidden" name="csrf" value="([0-9a-f]+)"`)
	match := re.FindSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("missing token for %s", action)
	}
	return string(match[1])
}

func signIn(t *testing.T, h http.Handler, password string) *http.Cookie {
	t.Helper()
	page := request(t, h, "/login", nil, nil, 200)
	login := url.Values{"username": {"tester"}, "password": {password}, "csrf": {csrf(t, page, "/login")}}
	res := request(t, h, "/login", activeCookie(t, page), login, 303)
	if res.Header.Get("Location") != "/" {
		t.Fatal("login did not redirect to the protected page")
	}
	return activeCookie(t, res)
}

func TestAccessAndLogout(t *testing.T) {
	h, password := newHandler(t)
	res := request(t, h, "/years/2027/budget", nil, nil, 303)
	if res.Header.Get("Location") != "/login" {
		t.Fatal("expected sign-in redirect")
	}
	request(t, h, "/settings", nil, url.Values{}, 401)
	request(t, h, "/login", nil, url.Values{"username": {"tester"}, "password": {password}}, 403)
	session := signIn(t, h, password)
	page := request(t, h, "/", session, nil, 200)
	form := url.Values{"csrf": {csrf(t, page, "/logout")}}
	request(t, h, "/logout", session, url.Values{}, 403)
	request(t, h, "/settings", session, form, 403)
	other := signIn(t, h, password)
	request(t, h, "/logout", other, form, 403)
	request(t, h, "/logout", session, form, 303)
	request(t, h, "/", session, nil, 303)
	request(t, h, "/", other, nil, 200)
}

func TestChangePasswordRevokesAllSessions(t *testing.T) {
	h, password := newHandler(t)
	first, second := signIn(t, h, password), signIn(t, h, password)
	page := request(t, h, "/settings", first, nil, 200)
	next := auth.RandomToken()
	form := url.Values{"current": {"wrong"}, "new": {next}, "confirm": {next}, "csrf": {csrf(t, page, "/settings")}}
	request(t, h, "/settings", first, form, 422)
	form.Set("current", password)
	form.Set("confirm", "mismatch")
	request(t, h, "/settings", first, form, 422)
	form.Set("confirm", next)
	request(t, h, "/settings", first, form, 303)
	request(t, h, "/", first, nil, 303)
	request(t, h, "/", second, nil, 303)
	login := request(t, h, "/login", nil, nil, 200)
	request(t, h, "/login", activeCookie(t, login), url.Values{
		"username": {"tester"}, "password": {password}, "csrf": {csrf(t, login, "/login")},
	}, 401)
	signIn(t, h, next)
}

func TestLoginRejections(t *testing.T) {
	h, _ := newHandler(t)
	page := request(t, h, "/login", nil, nil, 200)
	nonce := activeCookie(t, page)
	form := url.Values{"username": {"tester"}, "password": {"incorrect"}, "csrf": {csrf(t, page, "/login")}}
	request(t, h, "/login", activeCookie(t, request(t, h, "/login", nil, nil, 200)), form, 403)
	for range 5 {
		request(t, h, "/login", nonce, form, 401)
	}
	res := request(t, h, "/login", nonce, form, 429)
	if res.Header.Get("Retry-After") == "" {
		t.Fatal("missing retry interval")
	}
}

func TestHTTPSAndOrigin(t *testing.T) {
	h, password := newHandler(t)
	for _, tc := range []struct {
		url, peer, forwarded string
		status               int
	}{
		{"http://test.example/login", "127.0.0.1:8000", "", 403},
		{"http://test.example/login", "192.0.2.5:8000", "https", 403},
		{"http://test.example/login", "127.0.0.1:8000", "https", 200},
		{"https://wrong.example/login", "127.0.0.1:8000", "https", 403},
	} {
		req := httptest.NewRequest("GET", tc.url, nil)
		req.RemoteAddr = tc.peer
		req.Header.Set("X-Forwarded-Proto", tc.forwarded)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("request %+v got %d", tc, w.Code)
		}
	}
	session := signIn(t, h, password)
	page := request(t, h, "/", session, nil, 200)
	form := url.Values{"csrf": {csrf(t, page, "/logout")}}
	req := httptest.NewRequest("POST", origin+"/logout", strings.NewReader(form.Encode()))
	req.Header.Set("Origin", "https://wrong.example")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(session)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Error("cross-origin logout accepted")
	}
	request(t, h, "/", session, nil, 200)
}

func TestInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ env, origin, secret string }{
		{"", origin, auth.RandomToken()},
		{"TEST", "http://test.example", auth.RandomToken()},
		{"TEST", origin + "/path", auth.RandomToken()},
		{"TEST", origin, ""},
		{"TEST", origin, strings.Repeat("0", 64)},
	} {
		if _, err := New(nil, tc.env, tc.origin, tc.secret); err == nil {
			t.Fatal("invalid server configuration accepted")
		}
	}
}
