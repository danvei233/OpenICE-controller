package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"openice/sdk"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveInspection(t *testing.T) {
	cs, e := LoadContracts(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	m := sdk.Manifest{Package: "com.example.p", Name: "N", Author: "A", Description: "D", Version: "1.0.0", Types: []string{"plugin"}, Functions: []sdk.Function{{Name: "info"}}, Routes: []sdk.Route{{Method: "GET", Path: "/info"}}}
	b, _ := json.Marshal(m)
	for _, tt := range []struct {
		name, entry    string
		method         uint16
		scan, platform bool
	}{{"valid", Target(), zip.Store, true, true}, {"missing arch", otherPlatform(), zip.Store, true, false}, {"unknown platform", "bin/other/plugin", zip.Store, false, false}, {"traversal", "../file", zip.Store, false, false}, {"backslash", "bin\\test", zip.Store, false, false}, {"compression", Target(), zip.Deflate, false, false}, {"duplicate", "manifest.json", zip.Store, false, false}} {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "test.zip")
			f, _ := os.Create(file)
			w := zip.NewWriter(f)
			wr, _ := w.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
			wr.Write(b)
			wr, _ = w.CreateHeader(&zip.FileHeader{Name: tt.entry, Method: tt.method})
			wr.Write([]byte("sample"))
			w.Close()
			f.Close()
			a, e := Scan(file, cs)
			if (e == nil) != tt.scan {
				t.Fatal(e)
			}
			if tt.scan {
				p, _, e := a.Extract(t.TempDir(), cs)
				if (e == nil) != tt.platform {
					t.Fatal(e)
				}
				if tt.platform {
					got, e := os.ReadFile(p)
					if e != nil || string(got) != "sample" {
						t.Fatal(e)
					}
				}
			}
		})
	}
}
func otherPlatform() string {
	if Target() == "bin/linux_arm64/plugin" {
		return "bin/windows_arm64/plugin.exe"
	}
	return "bin/linux_arm64/plugin"
}
func TestValidateRoutesAndCoreDependency(t *testing.T) {
	cs, e := LoadContracts(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	m := sdk.Manifest{Package: "com.example.valid", Name: "N", Author: "A", Description: "D", Version: "1.0.0", Types: []string{"plugin"}, Dependencies: map[string]string{"core": "^1.0.0"}, Routes: []sdk.Route{{Method: "GET", Path: "/info"}}, Functions: []sdk.Function{{Name: "info"}}}
	if e := Validate(m, cs); e != nil {
		t.Fatal("core dependency rejected", e)
	}
	m.Routes = append(m.Routes, sdk.Route{Method: "GET", Path: "/item/:id"}, sdk.Route{Method: "GET", Path: "/item/:name"})
	if e := Validate(m, cs); e == nil {
		t.Error("conflicting gin routes accepted")
	}
}
func TestScanValidatesPhysicalZIPMetadata(t *testing.T) {
	cs, e := LoadContracts(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	manifest, e := os.ReadFile("../../examples/provider/manifest.json")
	if e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"count", "disk", "huge metadata", "local name", "zip64", "hidden data"} {
		t.Run(mode, func(t *testing.T) {
			var b bytes.Buffer
			z := zip.NewWriter(&b)
			for _, n := range []string{"manifest.json", Target()} {
				h := zip.FileHeader{Name: n}
				if mode == "huge metadata" {
					h.Comment = strings.Repeat("x", 10000)
				}
				w, e := z.CreateHeader(&h)
				if e != nil {
					t.Fatal(e)
				}
				if n == "manifest.json" {
					w.Write(manifest)
				} else {
					w.Write([]byte("example"))
				}
			}
			if e := z.Close(); e != nil {
				t.Fatal(e)
			}
			raw := b.Bytes()
			end := raw[len(raw)-22:]
			cd := int(binary.LittleEndian.Uint32(end[16:20]))
			switch mode {
			case "count":
				binary.LittleEndian.PutUint16(end[8:], 1)
				binary.LittleEndian.PutUint16(end[10:], 1)
			case "disk":
				binary.LittleEndian.PutUint16(end[4:], 1)
			case "local name":
				raw[30] = 'x'
			case "zip64":
				binary.LittleEndian.PutUint16(raw[cd+6:], 45)
			case "hidden data":
				raw = append([]byte{1, 2, 3, 4}, raw...)
			}
			file := filepath.Join(t.TempDir(), "fixture.zip")
			if e := os.WriteFile(file, raw, 0600); e != nil {
				t.Fatal(e)
			}
			if _, e := Scan(file, cs); e == nil {
				t.Fatal("malformed archive accepted")
			}
		})
	}
}
