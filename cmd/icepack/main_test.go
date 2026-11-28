package main

import (
	"archive/zip"
	"openice/internal/bundle"
	"os"
	"path/filepath"
	"testing"
)

func TestStorePlatformImagesAndManifest(t *testing.T) {
	dir := t.TempDir()
	image := filepath.Join(dir, "image")
	if e := os.WriteFile(image, []byte("sample"), 0600); e != nil {
		t.Fatal(e)
	}
	out := filepath.Join(dir, "plugin", "echo.zip")
	e := pack("../../examples/provider/manifest.json", out, []string{"linux_amd64=" + image, "windows_amd64=" + image}, "../../Interface")
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.OpenReader(out)
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	want := map[string]bool{"manifest.json": true, "bin/linux_amd64/plugin": true, "bin/windows_amd64/plugin.exe": true}
	for _, f := range z.File {
		if !want[f.Name] || f.Method != zip.Store {
			t.Fatalf("bad entry: %s / %d", f.Name, f.Method)
		}
		delete(want, f.Name)
	}
	if len(want) != 0 {
		t.Fatal("missing files", want)
	}
	cs, e := bundle.LoadContracts("../../Interface")
	if e != nil {
		t.Fatal(e)
	}
	a, e := bundle.Scan(out, cs)
	if e != nil {
		t.Fatalf("loader rejected icepack output: %v", e)
	}
	if a.Platform != "" {
		path, _, e := a.Extract(t.TempDir(), cs)
		if e != nil {
			t.Fatal(e)
		}
		data, e := os.ReadFile(path)
		if e != nil || string(data) != "sample" {
			t.Fatalf("image extraction: %s, %v", data, e)
		}
	}
}
func TestInvalidTargetPreservesDestination(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "old")
	os.WriteFile(out, []byte("previous"), 0600)
	err := pack("../../examples/provider/manifest.json", out, []string{"../linux=" + out}, "../../Interface")
	if err == nil {
		t.Fatal("invalid target accepted")
	}
	b, err := os.ReadFile(out)
	if err != nil || string(b) != "previous" {
		t.Fatalf("destination changed: %q, %v", b, err)
	}
}
