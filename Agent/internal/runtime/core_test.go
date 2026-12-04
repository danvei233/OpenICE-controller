package runtime

import (
	"context"
	"encoding/json"
	"testing"

	"openice/internal/bundle"
	"openice/sdk"
)

func TestCoreInfoCallbackUsesHostManifest(t *testing.T) {
	const pkg = "com.example.consumer"
	core := CoreManifest
	core.Name = "OPENICE Controller"
	core.Description = "Controller extension host"
	m := NewWithCore(t.TempDir(), nil, nil, nil, nil, core)
	t.Cleanup(m.Close)
	m.items[pkg] = &entry{archive: bundle.Archive{Manifest: sdk.Manifest{
		Package: pkg, Dependencies: map[string]string{"core": "^1.0.0"},
	}}}

	reply, err := m.callback(context.Background(), pkg, "call", json.RawMessage(`{"package":"core","function":"info","input":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	info, ok := reply.(sdk.Manifest)
	if !ok || info.Package != "core" || info.Name != "OPENICE Controller" || info.Description != "Controller extension host" {
		t.Fatalf("unexpected Core callback reply: %+v", reply)
	}
}
