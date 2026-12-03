package sdk

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func testManifest() Manifest {
	return Manifest{Package: "com.example.test", Name: "Test", Version: "1.0.0", Author: "Tester", Description: "test", Types: []string{"service"}, Routes: []Route{{Method: "GET", Path: "/info"}}, Functions: []Function{{Name: "info", Input: "{}", Output: "Manifest"}}}
}

func startPair(t *testing.T, m Manifest, setup Setup) Peer {
	t.Helper()
	t.Setenv("OPENICE_DB_PATH", filepath.Join(t.TempDir(), "data.sqlite"))
	a, b := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- serveConn(b, m, setup) }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p, err := Connect(ctx, a)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		a.Close()
		b.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("server did not exit on disconnect")
		}
	})
	return p
}

func TestInitRejectsUndeclaredRoute(t *testing.T) {
	p := startPair(t, testManifest(), func(ctx context.Context, a *App) error { return a.Handle("GET", "/secret", func(*gin.Context) {}) })
	if _, err := p.Init(context.Background(), nil); err == nil {
		t.Fatal("undeclared route accepted")
	}
}

func TestConnectRejectsChangedPeerCertificate(t *testing.T) {
	host, child := net.Pipe()
	defer host.Close()
	defer child.Close()
	pinned, err := identity()
	if err != nil {
		t.Fatal(err)
	}
	changed, err := identity()
	if err != nil {
		t.Fatal(err)
	}
	serverErr := make(chan error, 1)
	go func() {
		defer child.Close()
		roots, err := readHello(child)
		if err != nil {
			serverErr <- err
			return
		}
		if err := writeHello(child, pinned); err != nil {
			serverErr <- err
			return
		}
		s := tls.Server(child, &tls.Config{NextProtos: []string{"h2"}, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots, Certificates: []tls.Certificate{changed}})
		serverErr <- s.Handshake()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if _, err := Connect(ctx, host); err == nil {
		t.Fatal("connected despite changed peer identity")
	}
	if e := <-serverErr; e == nil {
		t.Fatal("TLS session accepted a different certificate")
	}
}

func TestInitRejectsMissingFunction(t *testing.T) {
	m := testManifest()
	m.Functions = append(m.Functions, Function{Name: "other", Input: "{}", Output: "{}"})
	p := startPair(t, m, nil)
	if _, err := p.Init(context.Background(), nil); err == nil {
		t.Fatal("missing declared function accepted")
	}
}

func TestCallbacksAndInfoAcrossAuthenticatedPipe(t *testing.T) {
	m := testManifest()
	m.Routes = append(m.Routes, Route{Method: "POST", Path: "/query"})
	p := startPair(t, m, func(ctx context.Context, a *App) error {
		a.Handle("POST", "/query", func(c *gin.Context) {
			var v map[string]string
			if err := a.Config(c.Request.Context(), &v); err != nil {
				c.String(500, err.Error())
				return
			}
			c.Header("X-Result", v["mode"])
			c.String(201, c.Query("id"))
		})
		return nil
	})
	type trace struct{}
	callback := func(ctx context.Context, op string, in json.RawMessage) (any, error) {
		if ctx.Value(trace{}) != "request" || op != "config" {
			t.Errorf("unexpected callback scope: %s, %v", op, ctx.Value(trace{}))
		}
		return map[string]string{"mode": "verified"}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := p.Init(ctx, callback)
	if err != nil || got.Package != m.Package {
		t.Fatalf("init: %v, %v", got, err)
	}
	info, err := p.Call(ctx, "info", json.RawMessage("{}"))
	if err != nil {
		t.Fatal(err)
	}
	var decoded Manifest
	if err := json.Unmarshal(info, &decoded); err != nil || decoded.Package != "com.example.test" {
		t.Fatalf("info = %s", info)
	}
	res, err := p.HTTP(context.WithValue(ctx, trace{}, "request"), Request{Method: "POST", URI: "/query?id=42", Header: http.Header{"Content-Type": {"application/json"}}})
	if err != nil || res.Status != 201 || res.Header.Get("X-Result") != "verified" || string(res.Body) != "42" {
		t.Fatalf("HTTP: %+v, %v", res, err)
	}
}

func TestFailedSecondInitKeepsOriginalHostCallback(t *testing.T) {
	m := testManifest()
	m.Functions = append(m.Functions, Function{Name: "mode", Input: "{}", Output: "string"})
	p := startPair(t, m, func(ctx context.Context, a *App) error {
		return a.RegisterFunc("mode", func(ctx context.Context, input json.RawMessage) (any, error) {
			var mode string
			e := a.Config(ctx, &mode)
			return mode, e
		})
	})
	ctx := context.Background()
	if _, e := p.Init(ctx, func(context.Context, string, json.RawMessage) (any, error) { return "primary", nil }); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Init(ctx, func(context.Context, string, json.RawMessage) (any, error) {
		return nil, errors.New("unexpected replacement")
	}); e == nil {
		t.Fatal("unexpected second init")
	}
	got, e := p.Call(ctx, "mode", nil)
	if e != nil || string(got) != "\"primary\"" {
		t.Fatalf("after second init: %s, %v", got, e)
	}
}

func TestHTTPRejectsUnusableHeaderAndStatusBeforeReturningToHost(t *testing.T) {
	m := testManifest()
	m.Routes = append(m.Routes, Route{Method: "GET", Path: "/bad"})
	p := startPair(t, m, func(ctx context.Context, a *App) error {
		a.Handle("GET", "/bad", func(c *gin.Context) {
			if c.Query("mode") == "status" {
				c.Status(999)
				return
			}
			c.Header("X-Text", strings.Repeat("a", 70<<10))
			c.Status(200)
		})
		return nil
	})
	if _, e := p.Init(context.Background(), nil); e != nil {
		t.Fatal(e)
	}
	for _, uri := range []string{"/bad?mode=status", "/bad?mode=header"} {
		if _, e := p.HTTP(context.Background(), Request{Method: "GET", URI: uri}); e == nil {
			t.Errorf("accepted %s", uri)
		}
	}
}
