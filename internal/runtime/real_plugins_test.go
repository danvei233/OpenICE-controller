package runtime_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"openice/internal/bootstrap"
	rt "openice/internal/runtime"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRealPlugins(t *testing.T) {
	source := os.Getenv("OPENICE_TEST_BUNDLES")
	if source == "" {
		t.Skip("set OPENICE_TEST_BUNDLES to icepack output for OS sandbox integration")
	}
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "plugin"), 0700)
	zz, _ := filepath.Glob(filepath.Join(source, "*.zip"))
	if len(zz) < 2 {
		t.Fatal("expected both example bundles")
	}
	for _, z := range zz {
		b, e := os.ReadFile(z)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(root, "plugin", filepath.Base(z)), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	m, store, e := bootstrap.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if m != nil {
			m.Close()
			store.Close()
		}
	}()
	provider, consumer := "com.example.provider", "com.example.consumer"
	if v, _ := m.Get(consumer); v.Enabled {
		t.Fatal("auto-enabled new plugin")
	}
	if e = m.Enable(consumer); e != nil {
		t.Fatal(e)
	}
	call := func() int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/echo", strings.NewReader(`{"text":"hello OPENICE"}`))
		r.Header.Set("Content-Type", "application/json")
		m.Serve(consumer, w, r)
		if w.Code == 200 && !strings.Contains(w.Body.String(), "hello OPENICE") {
			t.Fatal(w.Body.String())
		}
		return w.Code
	}
	if n := call(); n != 200 {
		t.Fatal(n, m.Log.Tail())
	}
	for _, p := range []string{provider, consumer} {
		if _, e = os.Stat(filepath.Join(root, "data/db", p, "main.sqlite")); e != nil {
			t.Fatal(e)
		}
	}
	if e = m.Disable(provider, false); e == nil {
		t.Fatal("expected dependent conflict")
	}
	if e = m.SetRoute(consumer, "POST", "/echo", false); e != nil || call() != 503 {
		t.Fatal("route switch", e)
	}
	if _, e = m.CallbackForTest(context.Background(), consumer, "call", json.RawMessage(`{"package":"com.example.provider","function":"echo","input":{"text":"still online"}}`)); e != nil {
		t.Fatal(e)
	}
	m.Close()
	store.Close()
	m = nil
	m, store, e = bootstrap.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	m.Restore()
	if v, _ := m.Get(consumer); v.Status != "running" || call() != 503 {
		t.Fatal(v)
	}
	if e = m.SetRoute(consumer, "POST", "/echo", true); e != nil || call() != http.StatusOK {
		t.Fatal(e)
	}
	m.StopProcessForTest(provider)
	until := time.Now().Add(4 * time.Second)
	for time.Now().Before(until) {
		v, _ := m.Get(consumer)
		if v.Status == "blocked" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if v, _ := m.Get(consumer); v.Status != "blocked" {
		t.Fatal("consumer was not blocked after provider exit")
	}
	if e = m.Disable(provider, true); e != nil {
		t.Fatal(e)
	}
	if e = m.Enable(consumer); e != nil {
		t.Fatal(e)
	}
	// Simulate a persisted approval for an older artifact with identical metadata.
	v, err := m.Get(provider)
	if err != nil {
		t.Fatal(err)
	}
	if e = store.Transaction(context.Background(), func(tx rt.StateTx) error {
		return tx.Enable(v.ID, strings.Repeat("0", 64))
	}); e != nil {
		t.Fatal(e)
	}
	m.Close()
	store.Close()
	m = nil
	m, store, e = bootstrap.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	m.Restore()
	if v, _ := m.Get(provider); v.Status == "running" || !strings.Contains(v.Error, "archive changed") {
		t.Fatal(v)
	}
}
