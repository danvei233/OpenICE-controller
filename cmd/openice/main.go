package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/gofrs/flock"
	"io"
	"net"
	"net/http"
	"net/url"
	"openice/clientauth"
	"openice/internal/auth"
	"openice/internal/bootstrap"
	"openice/internal/controller"
	rt "openice/internal/runtime"
	"openice/internal/server"
	"openice/internal/storage"
	"openice/web"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type sessionFile struct{ Origin, Secret string }

func defaultRoot() string {
	if h := os.Getenv("OPENICE_HOME"); h != "" {
		return h
	}
	x, e := os.Executable()
	if e == nil {
		return filepath.Dir(x)
	}
	return "."
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "OPENICE:", e)
		os.Exit(1)
	}
}
func run(args []string) error {
	mode := "desktop"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		mode = args[0]
		args = args[1:]
	}
	f := flag.NewFlagSet("openice "+mode, flag.ContinueOnError)
	home := f.String("home", defaultRoot(), "runtime directory")
	listen := f.String("listen", "127.0.0.1:18820", "public API address")
	debug := f.Bool("debug", false, "bypass API key on loopback")
	cert := f.String("tls-cert", "", "TLS certificate PEM")
	key := f.String("tls-key", "", "TLS private key PEM")
	method := f.String("method", "GET", "token: HTTP method")
	target := f.String("target", "/api/v1/status", "token: request path including query")
	bodyFile := f.String("body", "", "token: request body file")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() > 0 {
		return errors.New("unexpected arguments")
	}
	root, e := filepath.Abs(*home)
	if e != nil {
		return e
	}
	switch mode {
	case "serve":
		return serve(root, *listen, *debug, *cert, *key)
	case "desktop", "web":
		u, e := launch(root)
		if e != nil {
			return e
		}
		if mode == "web" {
			return controller.OpenBrowser(u)
		}
		return controller.OpenDesktop(u)
	case "token":
		id, k, e := credential(root, false)
		if e != nil {
			return e
		}
		req, e := http.NewRequest(strings.ToUpper(*method), "http://localhost"+*target, nil)
		if e != nil {
			return e
		}
		if !strings.HasPrefix(*target, "/") {
			return errors.New("target must start with /")
		}
		var body []byte
		if *bodyFile != "" {
			body, e = os.ReadFile(*bodyFile)
			if e != nil {
				return e
			}
		}
		t, e := clientauth.Token(id, k, req, body)
		if e == nil {
			fmt.Println(t)
		}
		return e
	case "version":
		fmt.Println("OPENICE " + rt.CoreManifest.Version)
		return nil
	default:
		return errors.New("usage: openice [serve|web|desktop|token|version] [--home DIR]")
	}
}
func credential(root string, create bool) (string, []byte, error) {
	p := filepath.Join(root, "data/private/admin.key")
	b, e := os.ReadFile(p)
	if os.IsNotExist(e) && create {
		b = []byte(auth.Random())
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return "", nil, err
		}
		_, err = f.Write(b)
		ce := f.Close()
		if err != nil {
			return "", nil, err
		}
		if ce != nil {
			return "", nil, ce
		}
		e = nil
	}
	if e != nil {
		return "", nil, e
	}
	k, e := hex.DecodeString(strings.TrimSpace(string(b)))
	if e != nil || len(k) != 32 {
		return "", nil, errors.New("invalid admin key file")
	}
	return "local-admin", k, nil
}
func serve(root, address string, debug bool, cert, key string) error {
	gin.SetMode(gin.ReleaseMode)
	private := filepath.Join(root, "data/private")
	if e := privateDir(private); e != nil {
		return e
	}
	lock := flock.New(filepath.Join(private, "core.lock"))
	locked, e := lock.TryLock()
	if e != nil {
		return e
	}
	if !locked {
		return errors.New("runtime already running")
	}
	defer lock.Unlock()
	host, _, e := net.SplitHostPort(address)
	if e != nil {
		return e
	}
	loop := net.ParseIP(host).IsLoopback()
	tls := cert != "" && key != ""
	if (cert == "") != (key == "") {
		return errors.New("specify both TLS files")
	}
	if !loop && (!tls || debug) {
		return errors.New("remote API requires TLS and authentication")
	}
	if debug && !loop {
		return errors.New("debug requires a numeric loopback listener")
	}
	pub, e := net.Listen("tcp", address)
	if e != nil {
		return e
	}
	defer pub.Close()
	local, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	defer local.Close()
	for _, p := range []string{"db/core", "cache", "log"} {
		if e = privateDir(filepath.Join(root, "data", p)); e != nil {
			return e
		}
	}
	m, store, e := bootstrap.Open(root)
	if e != nil {
		return e
	}
	defer store.Close()
	defer m.Close()
	id, k, e := credential(root, true)
	if e != nil {
		return e
	}
	replay, e := storage.NewReplayStore(store.DB())
	if e != nil {
		return e
	}
	a := auth.New(replay, id, k)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	st := sessionFile{"http://" + local.Addr().String(), auth.Random()}
	s := server.Server{Manager: m, Auth: a, Gate: server.NewGate(st.Secret, st.Origin), Debug: debug, Shutdown: cancel}
	base := func(net.Listener) context.Context { return ctx }
	localSrv := &http.Server{Handler: s.Engine(true, web.Assets()), BaseContext: base, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	pubSrv := &http.Server{Handler: s.Engine(false, nil), BaseContext: base, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	state := filepath.Join(private, "runtime.json")
	b, _ := json.Marshal(st)
	tmp, e := os.CreateTemp(private, ".runtime-")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	if _, e = tmp.Write(b); e != nil {
		tmp.Close()
		return e
	}
	if e = tmp.Close(); e != nil {
		return e
	}
	if e = os.Rename(tmp.Name(), state); e != nil {
		return e
	}
	defer os.Remove(state)
	errs := make(chan error, 2)
	go func() { errs <- localSrv.Serve(local) }()
	go func() {
		if tls {
			errs <- pubSrv.ServeTLS(pub, cert, key)
		} else {
			errs <- pubSrv.Serve(pub)
		}
	}()
	m.Log.Write(rt.Core, "info", fmt.Sprintf("runtime ready · API %s · debug=%t", pub.Addr(), debug))
	fmt.Printf("OPENICE API %s · local controller %s\n", pub.Addr(), st.Origin)
	restored := make(chan struct{})
	go func() { defer close(restored); m.Restore() }()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	var failure error
	running := true
	for running {
		select {
		case <-ctx.Done():
			running = false
		case failure = <-errs:
			running = false
		case <-tick.C:
			a.Prune()
		}
	}
	cancel()
	m.Cancel()
	drain, finish := context.WithTimeout(context.Background(), 3*time.Second)
	defer finish()
	drained := make(chan struct{}, 2)
	for _, srv := range []*http.Server{localSrv, pubSrv} {
		go func(srv *http.Server) {
			if srv.Shutdown(drain) != nil {
				srv.Close()
			}
			drained <- struct{}{}
		}(srv)
	}
	<-drained
	<-drained
	<-restored
	return failure
}
func ticket(root string) (string, error) {
	b, e := os.ReadFile(filepath.Join(root, "data/private/runtime.json"))
	if e != nil {
		return "", e
	}
	var s sessionFile
	if e = json.Unmarshal(b, &s); e != nil {
		return "", e
	}
	u, e := url.Parse(s.Origin)
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid controller endpoint")
	}
	req, e := http.NewRequest("POST", s.Origin+"/launch", bytes.NewReader(nil))
	if e != nil {
		return "", e
	}
	req.Header.Set("Authorization", "Bearer "+s.Secret)
	c := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := c.Do(req)
	if e != nil {
		return "", e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("launcher: %s", res.Status)
	}
	var t struct{ Ticket string }
	if e = json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&t); e != nil || len(t.Ticket) != 64 {
		return "", errors.New("invalid launch reply")
	}
	return s.Origin + "/#ticket=" + t.Ticket, nil
}
func launch(root string) (string, error) {
	if u, e := ticket(root); e == nil {
		return u, nil
	}
	private := filepath.Join(root, "data/private")
	if e := privateDir(private); e != nil {
		return "", e
	}
	x, e := os.Executable()
	if e != nil {
		return "", e
	}
	cmd := exec.Command(x, "serve", "--home", root)
	detach(cmd)
	log, e := os.OpenFile(filepath.Join(private, "startup.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		return "", e
	}
	defer log.Close()
	cmd.Stdout = log
	cmd.Stderr = log
	if e = cmd.Start(); e != nil {
		return "", e
	}
	cmd.Process.Release()
	until := time.Now().Add(12 * time.Second)
	for time.Now().Before(until) {
		if u, e := ticket(root); e == nil {
			return u, nil
		}
		time.Sleep(120 * time.Millisecond)
	}
	return "", fmt.Errorf("runtime did not become ready; see %s", log.Name())
}
