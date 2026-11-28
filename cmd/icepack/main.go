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
func pack(manifest, out string, binaries []string, contractsDir string) error {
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
		err = add(dst, 0555, f)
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
	var b bins
	flag.Var(&b, "bin", "platform=image path (repeatable), e.g. linux_amd64=build/plugin")
	flag.Parse()
	if err := pack(*manifest, *out, b, *contracts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
