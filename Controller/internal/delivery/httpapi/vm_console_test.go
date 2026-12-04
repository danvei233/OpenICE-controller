package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danvei233/OpenICE-controller/Controller/internal/application"
	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
	"github.com/danvei233/OpenICE-controller/Controller/internal/infrastructure/store"
)

type consoleTestRemote struct{}

func (consoleTestRemote) Validate(domain.Node) error { return nil }
func (consoleTestRemote) Request(_ context.Context, _ domain.Node, _ string, path string, _ json.RawMessage) (json.RawMessage, error) {
	switch path {
	case "/api/v1/routes":
		return json.RawMessage(`[{"package":"com.example.presentation","method":"GET","path":"/p/com.example.presentation/vms","available":true},{"package":"com.example.presentation","method":"POST","path":"/p/com.example.presentation/vms/:id/power","available":true}]`), nil
	case "/p/com.example.presentation/vms":
		return json.RawMessage(`[{"id":"vm-a","name":"Alpha","state":"off","private":"ignored"},{"id":"vm-b","name":"Other VM","state":"running"}]`), nil
	}
	return nil, domain.ErrMissing
}

func TestVMConsoleGrantIsScopedAndRevocable(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "main.sqlite"), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := application.New(db, consoleTestRemote{})
	name, endpoint, secret := "node", "https://agent.example", strings.Repeat("a", 64)
	n, err := svc.SaveNode(context.Background(), "admin", "", application.NodeChange{Name: &name, Endpoint: &endpoint, Secret: &secret})
	if err != nil {
		t.Fatal(err)
	}
	machine := strings.Repeat("b", 64)
	engine := New(svc, nil, BrowserLogin{}, machine, nil)
	call := func(method, path, auth, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d, want %d (%s)", method, path, w.Code, want, w.Body)
		}
		return w
	}
	admin := "Bearer " + machine
	vmPath := "/api/v1/agents/" + n.ID + "/vms/vm-a"
	links := vmPath + "/console-links"
	guestPath := "/api/v1/vm-console"
	call(http.MethodGet, vmPath, "", "", 401)
	call(http.MethodGet, vmPath, admin, "", 200)
	issue := func(body string) (string, string) {
		t.Helper()
		w := call(http.MethodPost, links, admin, body, 201)
		var entry struct{ ID, Token string }
		if json.Unmarshal(w.Body.Bytes(), &entry) != nil || entry.ID == "" || entry.Token == "" {
			t.Fatal(w.Body.String())
		}
		return entry.ID, "Console " + entry.Token
	}
	id, guest := issue(`{"power":true}`)
	w := call(http.MethodGet, guestPath, guest, "", 200)
	if !strings.Contains(w.Body.String(), "Alpha") || strings.Contains(w.Body.String(), "Other VM") || strings.Contains(w.Body.String(), "agent.example") || strings.Contains(w.Body.String(), "private") {
		t.Fatal(w.Body.String())
	}
	call(http.MethodGet, "/api/v1/agents", guest, "", 401)
	call(http.MethodGet, guestPath, admin, "", 401)
	call(http.MethodPost, guestPath+"/power", guest, `{"action":"shutdown"}`, 409)
	w = call(http.MethodPost, guestPath+"/power", guest, `{"action":"start","vm":"vm-b"}`, 202)
	var task domain.Task
	if json.Unmarshal(w.Body.Bytes(), &task) != nil || task.ID == "" {
		t.Fatal(w.Body.String())
	}
	saved, err := svc.Task(context.Background(), task.ID)
	if err != nil || saved.Target != "vm-a" {
		t.Fatalf("task escaped grant VM: %+v %v", saved, err)
	}
	call(http.MethodGet, guestPath+"/tasks/"+task.ID, guest, "", 200)
	call(http.MethodPost, guestPath+"/power", guest, `{"action":"start"}`, 409)
	call(http.MethodPost, vmPath+"/power", admin, `{"action":"start"}`, 409)
	_, anotherGuest := issue(`{"power":true}`)
	call(http.MethodGet, guestPath+"/tasks/"+task.ID, anotherGuest, "", 404)
	_, readOnly := issue(`{"power":false}`)
	call(http.MethodGet, guestPath+"/tasks/"+task.ID, readOnly, "", 404)
	call(http.MethodPost, guestPath+"/power", readOnly, `{"action":"start"}`, 403)
	call(http.MethodDelete, strings.Replace(links, "vm-a", "vm-b", 1)+"/"+id, admin, "", 404)
	call(http.MethodDelete, links+"/"+id, admin, "", 204)
	call(http.MethodGet, guestPath, guest, "", 401)
	updatedEndpoint := "https://new-agent.example"
	if _, err := svc.SaveNode(context.Background(), "admin", n.ID, application.NodeChange{Endpoint: &updatedEndpoint}); err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, guestPath, anotherGuest, "", 401)
}
