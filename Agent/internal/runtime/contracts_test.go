package runtime

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"openice/internal/bundle"
	"openice/internal/domain/plugin"
	"openice/sdk"
)

func TestContractModeChangePreservesProvidersAndForwarding(t *testing.T) {
	const kind = "shared_lookup"
	manifest := func(pkg string) sdk.Manifest {
		return sdk.Manifest{
			Package: pkg, Name: pkg, Author: "Test", Description: "Lookup provider",
			Version: "1.0.0", Types: []string{"plugin", kind},
			Routes:    []sdk.Route{{Method: "GET", Path: "/info"}, {Method: "GET", Path: "/lookup"}},
			Functions: []sdk.Function{{Name: "info"}},
		}
	}
	first, second := manifest("com.test.first"), manifest("com.test.second")
	m, launcher, _ := launcherManager(t, first, second)
	dir := filepath.Join(m.Root, "Interface")
	var err error
	m.cs, err = bundle.LoadContracts(dir)
	if err != nil {
		t.Fatal(err)
	}
	shared, exclusive := false, true
	contract := bundle.Contract{Name: kind, Exclusive: &shared, Routes: []sdk.Route{{Method: "GET", Path: "/lookup"}}}
	if err := m.SetContract(contract); err != nil {
		t.Fatal(err)
	}
	for _, provider := range []sdk.Manifest{first, second} {
		if err := m.Enable(provider.Package); err != nil {
			t.Fatal(err)
		}
		launcher.processes[provider.Package].http = func(sdk.Request) sdk.Response {
			return sdk.Response{Status: http.StatusOK}
		}
	}
	check := func(unique bool, status int) {
		t.Helper()
		saved, err := bundle.LoadContracts(dir)
		if err != nil {
			t.Fatal(err)
		}
		view := m.Contracts()[1]
		if view.Contract.Unique() != unique || saved[kind].Unique() != unique || len(view.Providers) != 2 {
			t.Fatalf("want unique=%t, got view %+v and saved %+v", unique, view, saved[kind])
		}
		request := httptest.NewRequest("GET", "/c/"+kind+"/lookup", nil)
		response := httptest.NewRecorder()
		m.ServeContract(response, request)
		if response.Code != status {
			t.Fatalf("contract alias status %d, want %d", response.Code, status)
		}
	}
	check(false, 404)
	contract.Exclusive = &exclusive
	var conflict *plugin.ContractConflict
	if err := m.SetContract(contract); !errors.As(err, &conflict) || conflict.Owner != first.Package || conflict.Candidate != second.Package {
		t.Fatalf("want both enabled providers in conflict, got %v", err)
	}
	check(false, 404)
	if err := m.Disable(second.Package, false); err != nil {
		t.Fatal(err)
	}
	if err := m.SetContract(contract); err != nil {
		t.Fatal(err)
	}
	check(true, 200)
	contract.Exclusive = &shared
	if err := m.SetContract(contract); err != nil {
		t.Fatal(err)
	}
	check(false, 404)
	stillRunning, err := m.Get(first.Package)
	if err != nil || !stillRunning.Enabled || stillRunning.Status != "running" || len(launcher.launched) != 2 {
		t.Fatalf("changing contract mode affected a running provider: %+v (err %v), launches %v", stillRunning, err, launcher.launched)
	}
}

func TestContractForwardsOnlyMatchedContractRoutes(t *testing.T) {
	m, launcher, _ := launcherManager(t, sdk.Manifest{
		Package: "com.test.vms", Version: "1.0.0", Types: []string{"plugin", "vm_manager"},
		Routes: []sdk.Route{
			{Method: "GET", Path: "/vms/:id"},
			{Method: "GET", Path: "/vms/private"},
			{Method: "POST", Path: "/vms/:id"},
		},
	})
	m.cs = bundle.Contracts{
		"vm_manager": {Name: "vm_manager", Prefix: "/c/compute", Routes: []sdk.Route{{Method: "GET", Path: "/vms/:id"}}},
	}
	var requests []sdk.Request
	check := func(method, path string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("apikey", "credential")
		req.Header.Set("X-Openice-Session", "proof")
		w := httptest.NewRecorder()
		m.ServeContract(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: status %d, want %d", method, path, w.Code, want)
		}
	}
	check("GET", "/c/compute/vms/vm-1", 503)
	if err := m.Enable("com.test.vms"); err != nil {
		t.Fatal(err)
	}
	launcher.processes["com.test.vms"].http = func(req sdk.Request) sdk.Response {
		requests = append(requests, req)
		return sdk.Response{Status: http.StatusOK}
	}
	check("GET", "/c/compute/vms/vm-1?format=json", 200)
	check("GET", "/c/compute/vms/private", 404)
	check("POST", "/c/compute/vms/vm-1", 404)
	check("GET", "/c/vm_manager/vms/vm-1", 404)
	if len(requests) != 1 || requests[0].URI != "/vms/vm-1?format=json" ||
		requests[0].Header.Get("apikey") != "" || requests[0].Header.Get("X-Openice-Session") != "" {
		t.Fatalf("forwarded requests: %#v", requests)
	}
	checkCatalog := func(available bool) {
		t.Helper()
		var aliases []RouteCapability
		for _, route := range m.Routes() {
			if route.Contract != "" {
				aliases = append(aliases, route)
			}
		}
		if len(aliases) != 1 || aliases[0].Path != "/c/compute/vms/:id" || aliases[0].Available != available {
			t.Fatalf("contract route catalog: %+v", aliases)
		}
	}
	checkCatalog(true)
	m.items["com.test.vms"].off = map[string]bool{"GET /vms/:id": true}
	check("GET", "/c/compute/vms/vm-1", 503)
	checkCatalog(false)
	if len(requests) != 1 {
		t.Fatal("disabled route reached the provider")
	}
}

func TestExclusiveContractSerializesConcurrentEnableAndRestore(t *testing.T) {
	const kind = "vm_manager"
	a := sdk.Manifest{Package: "com.test.first", Version: "1.0.0", Types: []string{kind}}
	b := sdk.Manifest{Package: "com.test.second", Version: "1.0.0", Types: []string{kind}}
	t.Run("concurrent enable", func(t *testing.T) {
		m, f, _ := launcherManager(t, a, b)
		m.cs = bundle.Contracts{kind: {Name: kind}}
		var jobs sync.WaitGroup
		results := make(chan error, 2)
		for _, pkg := range []string{a.Package, b.Package} {
			jobs.Go(func() { results <- m.Enable(pkg) })
		}
		jobs.Wait()
		close(results)
		var successful int
		for err := range results {
			if err == nil {
				successful++
			}
		}
		if successful != 1 || len(f.launched) != 1 || m.Contracts()[0].ActiveProvider != f.launched[0] {
			t.Fatalf("successful enables %d, launched %v", successful, f.launched)
		}
	})
	t.Run("restore two legacy approvals", func(t *testing.T) {
		m, f, _ := launcherManager(t, a, b)
		m.cs = bundle.Contracts{kind: {Name: kind}}
		for _, name := range []string{a.Package, b.Package} {
			m.items[name].record.Enabled = true
			m.items[name].record.ApprovedArchive = "archive:" + name
		}
		m.Restore()
		other, _ := m.Get(b.Package)
		if len(f.launched) != 1 || f.launched[0] != a.Package || other.Enabled || other.Status != "blocked" || !strings.Contains(other.Error, a.Package) {
			t.Fatalf("launches %v; other status %+v", f.launched, other)
		}
	})
}
