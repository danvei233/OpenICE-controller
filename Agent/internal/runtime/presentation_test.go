package runtime_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"openice/internal/bootstrap"
	"openice/internal/bundle"
)

func TestPluginPresentation(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plugin")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "example.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	manifest := `{"package":"com.test.presentation","name":"Demo","version":"1.0.0","author":"Tests","description":"## Markdown","project_url":"https://example.com","license":"MIT","logo":"runtime","types":["plugin"],"functions":[{"name":"info","docs":{"summary":"Returns metadata","output":{"type":"object"}}}],"routes":[{"method":"GET","path":"/info"}],"config_schema":[{"type":"section","label":"General"},{"type":"number","name":"port","label":"Port","required":true,"minimum":1,"default":42},{"type":"text","name":"tag","label":"Tag","pattern":"^[a-z]+$"}]}`
	item, err := z.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = item.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}

	imageStub, err := z.CreateHeader(&zip.FileHeader{Name: bundle.Target(), Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = imageStub.Write([]byte("test image")); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	pkg := "com.test.presentation"
	m, s, err := bootstrap.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if m != nil {
			m.Close()
			s.Close()
		}
	})
	info, err := m.Get(pkg)
	if err != nil {
		t.Fatalf("%v: %+v", err, m.Log.Tail())
	}
	b, _ := json.Marshal(info)
	for _, needle := range []string{"https://example.com", "MIT", "Returns metadata", "config_schema"} {
		if !bytes.Contains(b, []byte(needle)) {
			t.Errorf("missing %s in %s", needle, b)
		}
	}
	cfg, err := m.Config(pkg)
	if err != nil || string(cfg) != `{"port":42}` {
		t.Fatalf("default config: %s, %v", cfg, err)
	}
	for _, invalid := range []string{`{"port":"42"}`, `{"port":0}`, `{"port":5,"tag":"123"}`} {
		if m.SetConfig(pkg, []byte(invalid)) == nil {
			t.Fatalf("accepted invalid config: %s", invalid)
		}
	}
	if err = m.SetConfig(pkg, []byte(`{"port":7,"tag":"ok"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = m.SetLogo(pkg, []byte("<svg/>")); err == nil {
		t.Fatal("accepted active image markup")
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var imageBytes bytes.Buffer
	if err = png.Encode(&imageBytes, img); err != nil {
		t.Fatal(err)
	}
	digest, err := m.SetLogo(pkg, imageBytes.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	two, err := m.SetLogo(pkg, imageBytes.Bytes())
	if err != nil || two != digest {
		t.Fatalf("logo did not deduplicate: %s %s %v", digest, two, err)
	}
	if err = m.Scan(); err != nil {
		t.Fatal(err)
	}
	icon, err := m.Logo(pkg, digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = png.Decode(bytes.NewReader(icon)); err != nil {
		t.Fatal(err)
	}
	if err = m.Pin(pkg, true); err != nil {
		t.Fatal(err)
	}
	m.Close()
	s.Close()
	m, s, err = bootstrap.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	info, err = m.Get(pkg)
	if err != nil || !info.Pinned || info.LogoDigest != digest {
		t.Fatalf("reopened plugin: pinned=%t logo=%s error=%v", info.Pinned, info.LogoDigest, err)
	}
	cfg, err = m.Config(pkg)
	if err != nil || string(cfg) != `{"port":7,"tag":"ok"}` {
		t.Fatalf("reopened config: %s, %v", cfg, err)
	}
}
