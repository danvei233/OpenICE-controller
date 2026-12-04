package server

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/http/httptest"
	"openice/internal/bootstrap"
	"openice/internal/bundle"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestControllerGate(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	root := t.TempDir()
	m, store, e := bootstrap.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	defer m.Close()
	origin := "http://127.0.0.1:18821"
	s := &Server{Manager: m, Gate: NewGate("secret", origin), Shutdown: func() {}}
	h := s.Engine(true, fstest.MapFS{"index.html": {Data: []byte("dashboard")}})
	proof := ""
	send := func(method, path, data, auth, src string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, origin+path, bytes.NewBufferString(data))
		if src != "" {
			req.Header.Set("Origin", src)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if cookie != nil {
			req.AddCookie(cookie)
			req.Header.Set("X-Openice-Session", proof)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := send("GET", "/api/v1/plugins", "", "", "", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := send("POST", "/launch", "", "Bearer wrong", "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := send("POST", "/launch", "", "Bearer secret", "", nil)
	data, _ := io.ReadAll(w.Result().Body)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	var ticket map[string]string
	if e = json.Unmarshal(data, &ticket); e != nil || ticket["ticket"] == "" {
		t.Fatal(e)
	}
	if w = send("POST", "/session", string(data), "", "https://elsewhere.invalid", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = send("POST", "/session", string(data), "", origin, nil)
	cookies := w.Result().Cookies()
	var established struct{ Proof string }
	if e := json.Unmarshal(w.Body.Bytes(), &established); e != nil {
		t.Fatal(e)
	}
	if w.Code != 200 || len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatal(w.Code, cookies)
	}
	if w = send("POST", "/session", string(data), "", origin, nil); w.Code != 403 {
		t.Fatal("reused ticket", w.Code)
	}
	if w = send("GET", "/api/v1/status", "", "", "", cookies[0]); w.Code != 401 {
		t.Fatal("accepted cookie without origin proof")
	}
	proof = established.Proof
	if w = send("POST", "/api/v1/command", `{"command":"plugins"}`, "", "http://evil.invalid", cookies[0]); w.Code != 403 {
		t.Fatal("CSRF", w.Code)
	}
	if w = send("POST", "/api/v1/command", `{"command":"plugins"}`, "", origin, cookies[0]); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = send("GET", "/p/core/info", "", "", "", cookies[0]); w.Code != 404 {
		t.Fatal("controller served plugin content", w.Code)
	}
	contract := `{"prefix":"/c/vms","routes":[{"method":"GET","path":"/machines"}],"functions":["list_vms"]}`
	if w = send("PUT", "/api/v1/contracts/vm_manager", contract, "", "http://evil.invalid", cookies[0]); w.Code != 403 {
		t.Fatal("contract write without matching origin", w.Code)
	}
	if w = send("PUT", "/api/v1/contracts/vm_manager", contract, "", origin, cookies[0]); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = send("GET", "/api/v1/contracts", "", "", "", cookies[0]); w.Code != 200 || !strings.Contains(w.Body.String(), `"route_prefix":"/c/vms"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	saved, err := bundle.LoadContracts(filepath.Join(root, "Interface"))
	if err != nil || saved["vm_manager"].Prefix != "/c/vms" {
		t.Fatal(saved, err)
	}
	shared := `{"unique":false,"prefix":"/c/vms","routes":[{"method":"GET","path":"/machines"}],"functions":["list_vms"]}`
	if w = send("PUT", "/api/v1/contracts/vm_manager", shared, "", origin, cookies[0]); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = send("PUT", "/api/v1/contracts/vm_manager", contract, "", origin, cookies[0]); w.Code != 200 {
		t.Fatal("legacy update omitting unique", w.Code, w.Body.String())
	}
	if w = send("GET", "/api/v1/contracts", "", "", "", cookies[0]); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"prefix":"/c/vms","unique":false`) ||
		strings.Contains(w.Body.String(), `"route_prefix":"/c/vms"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = send("DELETE", "/api/v1/contracts/vm_manager", "", "", origin, cookies[0]); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = send("DELETE", "/api/v1/contracts/plugin", "", "", origin, cookies[0]); w.Code != 409 {
		t.Fatal("deleted the base contract", w.Code)
	}
}

func TestDebugChecksBrowserOrigin(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	s := Server{Debug: true}
	h := s.Engine(false, nil)
	for _, q := range []struct {
		host, origin, site string
		reject             bool
	}{
		{"127.0.0.1:1234", "", "", false}, {"unrelated.invalid", "", "", true},
		{"127.0.0.1:1234", "http://127.0.0.1:9999", "same-site", true},
		{"127.0.0.1:1234", "", "cross-site", true},
	} {
		r := httptest.NewRequest("GET", "http://"+q.host+"/api/v1/status", nil)
		r.Header.Set("Origin", q.origin)
		r.Header.Set("Sec-Fetch-Site", q.site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if (w.Code == 403) != q.reject {
			t.Fatal(q, w.Code)
		}
	}
}
