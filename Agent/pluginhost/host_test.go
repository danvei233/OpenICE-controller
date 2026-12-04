package pluginhost_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openice/pluginhost"
	"openice/sdk"
)

func TestHostsReportTheirOwnCore(t *testing.T) {
	agent := openHost(t, pluginhost.Options{})
	controller := openHost(t, pluginhost.Options{
		CoreName:        "OPENICE Controller",
		CoreDescription: "Controller extension host",
		CoreRoutes: []sdk.Route{
			{Method: "GET", Path: "/api/v1/nodes"},
		},
	})

	for _, tt := range []struct {
		host                       *pluginhost.Host
		name, description, present string
		absent                     string
	}{
		{agent, "OPENICE", "插件运行时与管理 API", "/api/v1/status", "/api/v1/nodes"},
		{controller, "OPENICE Controller", "Controller extension host", "/api/v1/nodes", "/api/v1/status"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := json.Marshal(tt.host.Catalog())
			if err != nil {
				t.Fatal(err)
			}
			var catalog []struct {
				ID      *uint `json:"id"`
				Enabled bool  `json:"enabled"`
				Status  string
				Name    string
			}
			if err := json.Unmarshal(raw, &catalog); err != nil {
				t.Fatal(err)
			}
			if len(catalog) != 1 || catalog[0].ID == nil || *catalog[0].ID != 0 || !catalog[0].Enabled ||
				catalog[0].Status != "running" || catalog[0].Name != tt.name {
				t.Fatalf("unexpected Core catalog %s", raw)
			}

			w := httptest.NewRecorder()
			tt.host.Serve("core", w, httptest.NewRequest(http.MethodGet, "/info", nil))
			var info sdk.Manifest
			if w.Code != http.StatusOK {
				t.Fatalf("Core info: HTTP %d, body %s", w.Code, w.Body)
			}
			if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil {
				t.Fatal(err)
			}
			if info.Package != "core" || info.Name != tt.name || info.Description != tt.description || info.Version != "1.0.0" {
				t.Fatalf("unexpected Core info: %+v", info)
			}

			raw, err = json.Marshal(tt.host.Routes())
			if err != nil {
				t.Fatal(err)
			}
			var routes []struct {
				Package, Path string
				Available     bool
			}
			if err := json.Unmarshal(raw, &routes); err != nil {
				t.Fatal(err)
			}
			published := make(map[string]bool)
			for _, route := range routes {
				if route.Package == "core" {
					published[route.Path] = route.Available
				}
			}
			if _, absentPublished := published[tt.absent]; !published["/p/core/info"] || !published[tt.present] || absentPublished {
				t.Fatalf("unexpected Core routes: %v", published)
			}
		})
	}
}

func openHost(t *testing.T, opts pluginhost.Options) *pluginhost.Host {
	t.Helper()
	return openHostAt(t, t.TempDir(), opts)
}

func openHostAt(t *testing.T, home string, opts pluginhost.Options) *pluginhost.Host {
	t.Helper()
	host, err := pluginhost.Open(home, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Close(); err != nil {
			t.Errorf("close host: %v", err)
		}
	})
	return host
}

func TestHostRestoresItsOwnExamplePlugin(t *testing.T) {
	bundles := os.Getenv("OPENICE_TEST_BUNDLES")
	if bundles == "" {
		t.Skip("set OPENICE_TEST_BUNDLES to icepack output for OS sandbox integration")
	}
	install := func(t *testing.T, home string) {
		t.Helper()
		for _, name := range []string{"provider.zip", "consumer.zip"} {
			src, err := os.ReadFile(filepath.Join(bundles, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, "plugin", name), src, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	const (
		pkg     = "com.example.consumer"
		config  = `{"label":"controller"}`
		request = `{"text":"hello controller"}`
	)
	assertEcho := func(t *testing.T, host *pluginhost.Host, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(request))
		r.Header.Set("Content-Type", "application/json")
		host.Serve(pkg, w, r)
		if w.Code != status {
			t.Fatalf("echo: HTTP %d, expected %d; body %s; logs %v", w.Code, status, w.Body, host.Logs())
		}
		if status == http.StatusOK && strings.TrimSpace(w.Body.String()) != request {
			t.Fatalf("echo body: %s", w.Body)
		}
	}
	assertConfig := func(t *testing.T, host *pluginhost.Host, want string) {
		t.Helper()
		got, err := host.Config(pkg)
		if err != nil || string(got) != want {
			t.Fatalf("config: %s, %v; expected %s", got, err, want)
		}
	}

	localHome, agentHome := t.TempDir(), t.TempDir()
	opts := pluginhost.Options{CoreName: "OPENICE Controller"}
	local, agent := openHostAt(t, localHome, opts), openHostAt(t, agentHome, pluginhost.Options{})
	for _, target := range []struct {
		home string
		host *pluginhost.Host
	}{{localHome, local}, {agentHome, agent}} {
		install(t, target.home)
		if err := target.host.Scan(); err != nil {
			t.Fatal(err)
		}
	}
	assertEcho(t, local, http.StatusServiceUnavailable)
	if err := local.SetConfig(pkg, json.RawMessage(config)); err != nil {
		t.Fatal(err)
	}
	if err := local.Enable(pkg); err != nil {
		t.Fatalf("enable: %v; logs %v", err, local.Logs())
	}
	assertEcho(t, local, http.StatusOK)
	assertEcho(t, agent, http.StatusServiceUnavailable)
	assertConfig(t, agent, "{}")

	if err := local.Close(); err != nil {
		t.Fatal(err)
	}
	local = openHostAt(t, localHome, opts)
	assertEcho(t, local, http.StatusServiceUnavailable)
	if err := local.Restore(); err != nil {
		t.Fatalf("restore: %v; logs %v", err, local.Logs())
	}
	assertEcho(t, local, http.StatusOK)
	assertConfig(t, local, config)

	if err := local.SetRoute(pkg, http.MethodPost, "/echo", false); err != nil {
		t.Fatal(err)
	}
	assertEcho(t, local, http.StatusServiceUnavailable)
	if err := local.SetRoute(pkg, http.MethodPost, "/echo", true); err != nil {
		t.Fatal(err)
	}
	assertEcho(t, local, http.StatusOK)
	if err := local.Disable(pkg, false); err != nil {
		t.Fatal(err)
	}
	assertEcho(t, local, http.StatusServiceUnavailable)
}
