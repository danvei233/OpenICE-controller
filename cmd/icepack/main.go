// Command icepack assembles a multi-platform OPENICE bundle without ZIP compression.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"openice/internal/bundle"
	"openice/sdk"
)

type bins []string

func (b *bins) String() string     { return strings.Join(*b, ",") }
func (b *bins) Set(s string) error { *b = append(*b, s); return nil }

type presentationSources struct{ logo, ui string }

func pack(manifest, out string, binaries []string, contractsDir string, presentation ...presentationSources) error {
	if manifest == "" || out == "" || len(binaries) == 0 {
		return errors.New("required: -manifest FILE -out FILE -bin PLATFORM=FILE")
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	if len(data) > 65536 {
		return errors.New("manifest exceeds 64 KiB")
	}
	var m sdk.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	contracts, err := bundle.LoadContracts(contractsDir)
	if err != nil {
		return err
	}
	if err := bundle.Validate(m, contracts); err != nil {
		return err
	}
	files := map[string]string{}
	var keys []string
	for _, spec := range binaries {
		target, src, ok := strings.Cut(spec, "=")
		goos, arch, valid := strings.Cut(target, "_")
		if !ok || src == "" || !valid || (goos != "linux" && goos != "windows") || (arch != "amd64" && arch != "arm64" && arch != "x86") {
			return fmt.Errorf("invalid image target: %s", target)
		}
		dst := "bin/" + target + "/plugin"
		if goos == "windows" {
			dst += ".exe"
		}
		if _, ok := files[dst]; ok {
			return fmt.Errorf("duplicate platform: %s", target)
		}
		files[dst] = src
		keys = append(keys, dst)
	}
	var source presentationSources
	if len(presentation) > 0 {
		source = presentation[0]
	}
	if m.Logo != "" && m.Logo != "runtime" {
		if source.logo == "" {
			return fmt.Errorf("manifest declares %s; supply -logo FILE", m.Logo)
		}
		files[m.Logo] = source.logo
		keys = append(keys, m.Logo)
	} else if source.logo != "" {
		return errors.New("-logo requires a manifest with a bundled logo")
	}
	if pages := m.DeclaredWebPages(); len(pages) > 0 {
		if source.ui == "" {
			return errors.New("manifest declares web; supply -ui DIST")
		}
		count, total := 0, int64(0)
		err := filepath.WalkDir(source.ui, func(file string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			rel, e := filepath.Rel(source.ui, file)
			if e != nil {
				return e
			}
			rel = filepath.ToSlash(rel)
			info, e := entry.Info()
			if e != nil {
				return e
			}
			size := info.Size()
			if !bundle.WebAssetName(rel) || !info.Mode().IsRegular() || size < 1 || size > bundle.MaxWebFile {
				return fmt.Errorf("invalid UI asset: %s", rel)
			}
			count++
			total += size
			if count > 128 || total > bundle.MaxWeb {
				return errors.New("UI assets exceed 128 files or 8 MiB")
			}
			dst := "ui/" + rel
			files[dst] = file
			keys = append(keys, dst)
			return nil
		})
		if err != nil {
			return err
		}
		for _, page := range pages {
			if files["ui/"+page.Entry] == "" {
				return fmt.Errorf("UI build is missing federation entry %q for page %q", page.Entry, page.ID)
			}
		}
	} else if source.ui != "" {
		return errors.New("-ui requires a web declaration")
	}
	sort.Strings(keys)
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), ".icepack-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	z := zip.NewWriter(tmp)
	add := func(name string, mode os.FileMode, r io.Reader) error {
		header := zip.FileHeader{Name: name, Method: zip.Store}
		header.SetMode(mode)
		writer, err := z.CreateHeader(&header)
		if err != nil {
			return err
		}
		n, err := io.Copy(writer, io.LimitReader(r, (256<<20)+1))
		if err != nil {
			return err
		}
		if n > 256<<20 {
			return errors.New("image exceeds 256 MiB")
		}
		return nil
	}
	if err := add("manifest.json", 0444, bytes.NewReader(data)); err != nil {
		return err
	}
	for _, dst := range keys {
		f, err := os.Open(files[dst])
		if err != nil {
			return err
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			return err
		}
		if !st.Mode().IsRegular() || st.Size() == 0 {
			f.Close()
			return fmt.Errorf("invalid image: %s", files[dst])
		}
		mode := os.FileMode(0555)
		switch {
		case dst == m.Logo:
			if st.Size() > bundle.MaxLogo {
				f.Close()
				return errors.New("logo exceeds 512 KiB")
			}
			mode = 0444
		case strings.HasPrefix(dst, "ui/"):
			if st.Size() > bundle.MaxWebFile {
				f.Close()
				return errors.New("UI asset exceeds 4 MiB")
			}
			mode = 0444
		}
		err = add(dst, mode, f)
		f.Close()
		if err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	st, err := tmp.Stat()
	if err != nil {
		return err
	}
	if st.Size() > bundle.MaxArchive {
		return errors.New("archive exceeds host limit")
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), out)
}
func main() {
	manifest := flag.String("manifest", "", "manifest.json path")
	out := flag.String("out", "", "output .zip path")
	contracts := flag.String("interfaces", "Interface", "custom interface directory")
	logo := flag.String("logo", "", "bundled PNG, JPEG or GIF (matches manifest logo)")
	ui := flag.String("ui", "", "directory of compiled web assets")
	var b bins
	flag.Var(&b, "bin", "platform=image path (repeatable), e.g. linux_amd64=build/plugin")
	flag.Parse()
	if err := pack(*manifest, *out, b, *contracts, presentationSources{*logo, *ui}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
