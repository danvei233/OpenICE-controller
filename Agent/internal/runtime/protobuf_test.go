package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openice/examples/presentation/lookupv1"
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
	send("/vms/lookup", `{}`, http.StatusBadRequest)
	if calls != 0 {
		t.Fatalf("forwarded %d invalid requests", calls)
	}
	send("/c/vm_lookup/vms/lookup", `{"vmId":"demo"}`, http.StatusBadGateway)
	if calls != 1 {
		t.Fatalf("forwarded %d requests, want 1", calls)
	}
}

func TestTypedQueryRouteRejectsMissingRequiredFieldBeforeForwarding(t *testing.T) {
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
	method := lookupv1.File_vm_lookup_proto.Services().ByName("VMDirectory").Methods().ByName("Lookup")
	signature := sdk.Signature(method)
	queryRoute := sdk.Route{Method: http.MethodGet, Path: "/vms/query", Proto: &signature, InputLocation: "query"}
	contractRoute := queryRoute
	contractRoute.RequiredFields = []string{"vm_id"}
	manifest.Routes = append(manifest.Routes, queryRoute)
	m, launcher, _ := launcherManager(t, manifest)
	m.cs, err = bundle.LoadContracts("../../Interface")
	if err != nil {
		t.Fatal(err)
	}
	contract := m.cs["vm_lookup"]
	contract.Routes = append(contract.Routes, contractRoute)
	if err := contract.LoadProto("../../Interface"); err != nil {
		t.Fatal(err)
	}
	m.cs["vm_lookup"] = contract
	var queryFields []ContractInputField
	for _, view := range m.Contracts() {
		if view.Name == "vm_lookup" {
			queryFields = view.InputSchemas["GET /vms/query"]
			break
		}
	}
	if len(queryFields) != 2 || !queryFields[0].Required || queryFields[1].Required {
		t.Fatalf("contract query schema did not expose required/optional fields: %+v", queryFields)
	}
	if err := m.Enable(manifest.Package); err != nil {
		t.Fatal(err)
	}
	descriptor, err := os.ReadFile("../../Interface/vm_lookup.pb")
	if err != nil {
		t.Fatal(err)
	}
	interfaceDir := filepath.Join(m.Root, "Interface")
	if err := os.MkdirAll(interfaceDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(interfaceDir, "vm_lookup.pb"), descriptor, 0600); err != nil {
		t.Fatal(err)
	}
	for index := range contract.Routes {
		if contract.Routes[index].Method == http.MethodGet && contract.Routes[index].Path == "/vms/query" {
			contract.Routes[index].RequiredFields = nil
		}
	}
	if err := m.SetContract(contract); err != nil {
		t.Fatalf("making every query field optional required a plugin rebuild: %v", err)
	}
	for index := range contract.Routes {
		if contract.Routes[index].Method == http.MethodGet && contract.Routes[index].Path == "/vms/query" {
			contract.Routes[index].RequiredFields = []string{"vm_id"}
		}
	}
	if err := m.SetContract(contract); err != nil {
		t.Fatalf("restoring the required query field failed: %v", err)
	}

	calls := 0
	var received sdk.Request
	launcher.processes[manifest.Package].http = func(request sdk.Request) sdk.Response {
		calls++
		received = request
		return sdk.Response{
			Status: http.StatusOK, Body: []byte(`{"vmId":"demo"}`),
			Header: http.Header{"Content-Type": {"application/json"}},
		}
	}
	send := func(target string, body string, expected int) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, target, strings.NewReader(body))
		response := httptest.NewRecorder()
		m.ServeContract(response, request)
		if response.Code != expected {
			t.Fatalf("status %d, want %d: %s", response.Code, expected, response.Body)
		}
	}
	send("/c/vm_lookup/vms/query?requestId=1", "", http.StatusBadRequest)
	send("/c/vm_lookup/vms/query?vmId=demo&unknown=x", "", http.StatusBadRequest)
	if calls != 0 {
		t.Fatalf("forwarded %d invalid requests", calls)
	}
	send("/c/vm_lookup/vms/query?vmId=demo", "", http.StatusOK)
	if calls != 1 || received.Method != http.MethodGet || received.URI != "/vms/query?vmId=demo" {
		t.Fatalf("query forwarding: calls=%d request=%+v", calls, received)
	}
	send("/c/vm_lookup/vms/query?vmId=demo", `{"vmId":"body"}`, http.StatusBadRequest)
	if calls != 1 {
		t.Fatalf("forwarded a request with two input locations: %d", calls)
	}
}
