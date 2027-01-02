package httpserver

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/auth"
)

func TestTestSampleRouteLoadsOnlyInTEST(t *testing.T) {
	h, password := newHandler(t)
	session := signIn(t, h, password)
	token := h.(*server).auth.FormToken("/test/sample", session.Value)
	request(t, h, "/test/sample", session, url.Values{"csrf": {token}}, 303)
	checkPage(t, request(t, h, "/?sample=loaded", session, nil, 200), "Synthetic TEST sample loaded for 2027")
	var categories int
	if err := h.(*server).db.QueryRow("SELECT count(*) FROM categories").Scan(&categories); err != nil || categories != 6 {
		t.Fatalf("sample category count %d: %v", categories, err)
	}
	request(t, h, "/test/sample", session, url.Values{"csrf": {token}}, 422)

	live, err := New(h.(*server).db, "LIVE", origin, auth.RandomToken())
	if err != nil {
		t.Fatal(err)
	}
	liveToken, err := live.(*server).auth.Login(t.Context(), "tester", password)
	if err != nil {
		t.Fatal(err)
	}
	liveSession := &http.Cookie{Name: live.(*server).cookie, Value: liveToken}
	liveFormToken := live.(*server).auth.FormToken("/test/sample", liveSession.Value)
	request(t, live, "/test/sample", liveSession, url.Values{"csrf": {liveFormToken}}, 404)
	request(t, live, "/test/reset", liveSession, nil, 404)
	request(t, live, "/test/reset", liveSession, url.Values{"csrf": {"unused"}}, 404)
}
