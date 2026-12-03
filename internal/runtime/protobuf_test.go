package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"openice/internal/bundle"
	"openice/sdk"
)

func TestTypedRouteRejectsInvalidDataAtKernelBoundary(t *testing.T) {
	var manifest sdk.Manifest
	data, err := os.ReadFile("../../examples/presentation/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.WebPages = nil
	manifest.Sidebar = nil
	m, launcher, _ := launcherManager(t, manifest)
	m.cs, err = bundle.LoadContracts("../../Interface")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Enable(manifest.Package); err != nil {
		t.Fatal(err)
	}
	calls := 0
	launcher.processes[manifest.Package].http = func(sdk.Request) sdk.Response {
		calls++
		return sdk.Response{Status: http.StatusOK, Body: []byte(`{"requestId":false}`),
			Header: http.Header{"Content-Type": {"application/json"}}}
	}
	send := func(path, body string, expected int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if strings.HasPrefix(path, "/c/") {
			m.ServeContract(w, r)
		} else {
			m.Serve(manifest.Package, w, r)
		}
		if w.Code != expected {
			t.Fatalf("status %d, want %d: %s", w.Code, expected, w.Body)
		}
	}
	send("/c/vm_lookup/vms/lookup", `{"vmId":1}`, http.StatusBadRequest)
	send("/vms/lookup", `{"vmId":"demo","extra":true}`, http.StatusBadRequest)
	if calls != 0 {
		t.Fatalf("forwarded %d invalid requests", calls)
	}
	send("/c/vm_lookup/vms/lookup", `{"vmId":"demo"}`, http.StatusBadGateway)
	if calls != 1 {
		t.Fatalf("forwarded %d requests, want 1", calls)
	}
}
