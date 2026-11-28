//go:build windows || (linux && (amd64 || arm64))

package sandbox

import (
	"bufio"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type report struct{ Echo, DB, Secret, Peer, Env, Network, Code string }

func status(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}
func TestMain(m *testing.M) {
	if os.Getenv("OPENICE_OPTION_PROBE") == "1" {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		r := report{Echo: line, Env: os.Getenv("OPENICE_HOST_SECRET")}
		r.DB = status(os.WriteFile(os.Getenv("OPENICE_DB_PATH"), []byte("plugin-owned"), 0600))
		_, e := os.ReadFile(os.Getenv("OPENICE_OPTION_SECRET"))
		r.Secret = status(e)
		_, e = os.ReadFile(os.Getenv("OPENICE_OPTION_PEER"))
		r.Peer = status(e)
		dest := os.Getenv("OPENICE_OPTION_PORT")
		conn, e := net.DialTimeout("tcp", dest, time.Second)
		r.Network = status(e)
		if conn != nil {
			conn.Close()
		}
		exe, _ := os.Executable()
		if runtime.GOOS == "linux" {
			exe = "/plugin"
		}
		f, e := os.OpenFile(exe, os.O_WRONLY, 0)
		r.Code = status(e)
		if f != nil {
			f.Close()
		}
		json.NewEncoder(os.Stdout).Encode(r)
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func fixture(t *testing.T) (Config, string, string) {
	t.Helper()
	root := t.TempDir()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	// A regular Linux go test (or go test -race) can link the test binary
	// against libc. The sandbox exposes no host runtime libraries: build
	// the same fixture as an ordinary release plugin in that case.
	if runtime.GOOS == "linux" {
		obj, err := elf.Open(exe)
		if err != nil {
			t.Fatal(err)
		}
		dynamic := false
		for _, p := range obj.Progs {
			if p.Type == elf.PT_INTERP {
				dynamic = true
			}
		}
		obj.Close()
		if dynamic {
			exe = filepath.Join(root, "probe")
			build := exec.Command("go", "test", "-c", "-o", exe, "openice/internal/sandbox")
			build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=")
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build static probe: %v: %s", err, out)
			}
		}
	}
	f, e := os.Open(exe)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.New()
	_, e = io.Copy(h, f)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	return Config{ID: "test-a", Executable: exe, DataDir: filepath.Join(root, "data"), SHA256: hex.EncodeToString(h.Sum(nil)), Stderr: os.Stderr}, root, exe
}
func TestIsolationAndLifetime(t *testing.T) {
	c, root, _ := fixture(t)
	peer := c
	peer.ID = "test-b"
	peer.DataDir = filepath.Join(root, "peer")
	// Create an actual second plugin domain with its own private file.
	secret := filepath.Join(root, "host.secret")
	if e := os.WriteFile(secret, []byte("host only"), 0600); e != nil {
		t.Fatal(e)
	}
	srv, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	t.Setenv("OPENICE_HOST_SECRET", "unrelated credential")
	setOpts := func(target *Config, peerFile string) {
		target.Env = map[string]string{"OPENICE_OPTION_PROBE": "1", "OPENICE_OPTION_SECRET": secret, "OPENICE_OPTION_PEER": peerFile, "OPENICE_OPTION_PORT": srv.Addr().String()}
	}
	setOpts(&peer, secret)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	check := func(cfg Config) *Process {
		p, e := Start(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { p.Close() })
		p.Conn.SetDeadline(time.Now().Add(10 * time.Second))
		if _, e = fmt.Fprintln(p.Conn, "challenge"); e != nil {
			t.Fatal(e)
		}
		var r report
		if e = json.NewDecoder(p.Conn).Decode(&r); e != nil {
			p.Close()
			t.Fatalf("child protocol: %v (exit: %v)", e, p.Wait())
		}
		if r.Echo != "challenge\n" || r.DB != "ok" || r.Env != "" || r.Secret == "ok" || r.Peer == "ok" || r.Network == "ok" || r.Code == "ok" {
			t.Fatalf("isolation failed: %+v", r)
		}
		return p
	}
	q := check(peer)
	q.Close()
	setOpts(&c, filepath.Join(peer.DataDir, "main.sqlite"))
	p := check(c)
	if got, e := os.ReadFile(filepath.Join(c.DataDir, "main.sqlite")); e != nil || string(got) != "plugin-owned" {
		t.Fatalf("host data mismatch: %q %v", got, e)
	}
	cancel()
	completed := make(chan struct{})
	go func() { p.Wait(); close(completed) }()
	select {
	case <-completed:
	case <-time.After(5 * time.Second):
		t.Fatal("sandbox survived host cancellation")
	}
	// Restart with the same ACL and persistent database.
	ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	check(c).Close()
}
func TestRejectUnverifiedAndRedirectedPaths(t *testing.T) {
	c, root, _ := fixture(t)
	c.SHA256 = strings.Repeat("00", 32)
	if p, e := Start(context.Background(), c); e == nil {
		p.Close()
		t.Fatal("accepted wrong digest")
	}
	c.Env = map[string]string{"PATH": "untrusted"}
	if p, e := Start(context.Background(), c); e == nil {
		p.Close()
		t.Fatal("accepted process environment override")
	}
	c, _, _ = fixture(t)
	target := filepath.Join(root, "redirect")
	if e := os.Mkdir(target, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(target, c.DataDir); e != nil {
		t.Logf("directory link creation unavailable: %v", e)
		return
	}
	if p, e := Start(context.Background(), c); e == nil {
		p.Close()
		t.Fatal("accepted redirected data directory")
	}
}
