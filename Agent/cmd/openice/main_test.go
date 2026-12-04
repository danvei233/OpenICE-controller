package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublicListenPolicy(t *testing.T) {
	for _, x := range []struct {
		addr      string
		debug     bool
		cert, key string
	}{{"0.0.0.0:0", true, "", ""}, {"0.0.0.0:0", false, "", ""}, {"127.0.0.1:0", false, "cert", ""}} {
		if e := serve(t.TempDir(), x.addr, x.debug, x.cert, x.key); e == nil {
			t.Fatal("accepted unsafe listener")
		}
	}
}
func TestSingleRuntimeAndLauncher(t *testing.T) {
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := ln.Addr().String()
	ln.Close()
	root := t.TempDir()
	done := make(chan error, 1)
	go func() { done <- serve(root, addr, true, "", "") }()
	var u1 string
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		u1, e = ticket(root)
		if e == nil {
			break
		}
		select {
		case e := <-done:
			t.Fatal(e)
		default:
		}
		time.Sleep(40 * time.Millisecond)
	}
	if e != nil {
		t.Fatal(e)
	}
	client := http.Client{Timeout: 4 * time.Second}
	defer func() {
		req, _ := http.NewRequestWithContext(context.Background(), "POST", "http://"+addr+"/api/v1/shutdown", nil)
		res, e := client.Do(req)
		if e == nil {
			res.Body.Close()
		}
		select {
		case e = <-done:
			if e != nil {
				t.Error(e)
			}
		case <-time.After(4 * time.Second):
			t.Error("shutdown timeout")
		}
	}()
	u2, e := launch(root)
	if e != nil {
		t.Fatal(e)
	}
	a, _ := url.Parse(u1)
	b, _ := url.Parse(u2)
	if u1 == u2 || a.Host != b.Host {
		t.Fatal("launcher started a second kernel or reused a ticket")
	}
	if e = serve(root, "127.0.0.1:0", false, "", ""); e == nil || !strings.Contains(e.Error(), "already running") {
		t.Fatal(e)
	}
	res, e := client.Get("http://" + addr + "/api/v1/plugins")
	if e != nil {
		t.Fatal(e)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(data), `"id":0`) {
		t.Fatal(string(data))
	}
	if _, e = os.Stat(filepath.Join(root, "data/private/admin.key")); e != nil {
		t.Fatal(e)
	}
}
