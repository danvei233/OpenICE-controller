package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danvei233/OpenICE-controller/Controller/internal/infrastructure/localauth"
)

func TestBrowserSessionChecksWriteOriginAndMachineUsesOwnKey(t *testing.T) {
	legacy, api := strings.Repeat("a", 64), strings.Repeat("b", 64)
	admin, err := localauth.New(localauth.DefaultPassword)
	if err != nil {
		t.Fatal(err)
	}
	engine := New(nil, nil, BrowserLogin{Verify: admin.Verify, LoopbackOnly: true}, api, nil)
	req := func(method, path, origin, token, payload string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost:18830"+path, strings.NewReader(payload))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	login := `{"username":"admin","password":"change-me"}`
	same := "http://localhost:18830"
	if w := req("POST", "/api/v1/session", "http://other.local", "", login, nil); w.Code != 403 {
		t.Fatalf("cross-origin login: %d", w.Code)
	}
	foreign := httptest.NewRequest("POST", "http://other.local:18830/api/v1/session", strings.NewReader(login))
	foreign.Header.Set("Origin", "http://other.local:18830")
	refused := httptest.NewRecorder()
	engine.ServeHTTP(refused, foreign)
	if refused.Code != 403 {
		t.Fatalf("non-loopback host accepted local password: %d", refused.Code)
	}
	for _, payload := range []string{
		`{"username":"other","password":"change-me"}`,
		`{"username":"admin","password":"change-me "}`,
	} {
		if w := req("POST", "/api/v1/session", same, "", payload, nil); w.Code != 401 || len(w.Result().Cookies()) != 0 {
			t.Fatalf("invalid login %d: %s", w.Code, w.Body)
		}
	}
	if w := req("POST", "/api/v1/session", same, "", `{"token":"`+legacy+`"}`, nil); w.Code != 400 {
		t.Fatalf("legacy login status: %d", w.Code)
	}
	w := req("POST", "/api/v1/session", same, "", login, nil)
	if w.Code != 204 {
		t.Fatalf("login %d: %s", w.Code, w.Body)
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected session cookie: %v", cs)
	}
	if got := req("GET", "/api/v1/session", "", "", "", cs[0]).Code; got != 200 {
		t.Fatalf("session %d", got)
	}
	if got := req("DELETE", "/api/v1/session", "", "", "", cs[0]).Code; got != 403 {
		t.Fatalf("write without origin: %d", got)
	}
	if got := req("GET", "/api/v1/session", "", legacy, "", nil).Code; got != 401 {
		t.Fatalf("browser token accepted as machine key: %d", got)
	}
	if got := req("GET", "/api/v1/session", "", api, "", nil).Code; got != 200 {
		t.Fatalf("machine key: %d", got)
	}
	if got := req("DELETE", "/api/v1/session", same, "", "", cs[0]).Code; got != 204 {
		t.Fatalf("logout: %d", got)
	}
	if got := req("GET", "/api/v1/session", "", "", "", cs[0]).Code; got != 401 {
		t.Fatalf("revoked session accepted: %d", got)
	}
}

func TestLoginAttemptsExpireAndSeparateAddresses(t *testing.T) {
	rate := newLoginAttempts()
	start := time.Now()
	for range 12 {
		if !rate.allow("127.0.0.1", start) {
			t.Fatal("rate limit reached early")
		}
	}
	if rate.allow("127.0.0.1", start.Add(time.Second)) {
		t.Fatal("address exceeded attempts")
	}
	if !rate.allow("::1", start.Add(time.Second)) || !rate.allow("127.0.0.1", start.Add(time.Minute)) {
		t.Fatal("new address or expired window was throttled")
	}
}
