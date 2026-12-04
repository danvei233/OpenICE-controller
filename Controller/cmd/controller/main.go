package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/danvei233/OpenICE-controller/Controller/internal/application"
	"github.com/danvei233/OpenICE-controller/Controller/internal/delivery/httpapi"
	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
	"github.com/danvei233/OpenICE-controller/Controller/internal/infrastructure/agenthttp"
	"github.com/danvei233/OpenICE-controller/Controller/internal/infrastructure/localauth"
	"github.com/danvei233/OpenICE-controller/Controller/internal/infrastructure/store"
	"github.com/danvei233/OpenICE-controller/Controller/web"
	"github.com/gin-gonic/gin"
	"github.com/gofrs/flock"
	"openice/pluginhost"
	"openice/sdk"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}
	flags := flag.NewFlagSet("controller serve", flag.ContinueOnError)
	userConfig, err := os.UserConfigDir()
	if err != nil {
		userConfig = "."
	}
	defaultHome := os.Getenv("OPENICE_CONTROLLER_HOME")
	if defaultHome == "" {
		defaultHome = filepath.Join(userConfig, "OPENICE", "Controller")
	}
	homeFlag := flags.String("home", defaultHome, "Controller runtime directory")
	listen := flags.String("listen", "127.0.0.1:18830", "HTTP(S) listen address")
	cert := flags.String("tls-cert", "", "TLS certificate PEM")
	key := flags.String("tls-key", "", "TLS private key PEM")
	probe := flags.Duration("probe-interval", 30*time.Second, "Agent health probe interval (0 disables periodic probes)")
	noWeb := flags.Bool("no-web", false, "serve API only")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return errors.New("usage: controller [serve] [--home DIR] [--listen IP:PORT]")
	}
	if *probe < 0 || (*probe > 0 && *probe < 3*time.Second) {
		return errors.New("probe interval must be 0 or at least 3 seconds")
	}
	address, _, err := net.SplitHostPort(*listen)
	if err != nil {
		return err
	}
	tlsEnabled := *cert != "" && *key != ""
	if (*cert == "") != (*key == "") {
		return errors.New("provide both --tls-cert and --tls-key")
	}
	loopback := net.ParseIP(address).IsLoopback()
	if !loopback && !tlsEnabled {
		return errors.New("non-loopback Controller listener requires TLS")
	}
	password := os.Getenv("OPENICE_CONTROLLER_PASSWORD")
	if password == "" {
		password = localauth.DefaultPassword
	}
	defaultPassword := password == localauth.DefaultPassword
	if !loopback && defaultPassword {
		return errors.New("non-loopback Controller listener requires a custom OPENICE_CONTROLLER_PASSWORD")
	}
	admin, err := localauth.New(password)
	if err != nil {
		return err
	}
	if tlsEnabled {
		if _, err := tls.LoadX509KeyPair(*cert, *key); err != nil {
			return err
		}
	}
	home, err := filepath.Abs(*homeFlag)
	if err != nil {
		return err
	}
	private := filepath.Join(home, "data", "private")
	coreDB := filepath.Join(home, "data", "db", "core")
	for _, file := range []string{"admin.key", "runtime.json"} {
		if _, err = os.Lstat(filepath.Join(private, file)); !os.IsNotExist(err) {
			return errors.New("use a dedicated Controller --home; this runtime belongs to an Agent")
		}
	}
	for _, dir := range []string{private, coreDB, filepath.Join(home, "data", "cache"), filepath.Join(home, "data", "log")} {
		if err = privateDir(dir); err != nil {
			return err
		}
	}
	lock := flock.New(filepath.Join(private, "core.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("runtime already running")
	}
	defer lock.Unlock()
	machine, err := secretFile(filepath.Join(private, "controller-api.key"))
	if err != nil {
		return err
	}
	sealing, err := secretFile(filepath.Join(private, "controller-seal.key"))
	if err != nil {
		return err
	}
	plain, err := hex.DecodeString(sealing)
	if err != nil {
		return err
	}
	db, err := store.Open(filepath.Join(coreDB, "main.sqlite"), plain)
	if err != nil {
		return err
	}
	defer db.Close()
	gin.SetMode(gin.ReleaseMode)
	host, err := pluginhost.Open(home, pluginhost.Options{
		CoreName: "OPENICE Controller", CoreDescription: "主控工作台：Agent 节点、分类、任务和扩展插件",
		CoreRoutes: []sdk.Route{{Method: "GET", Path: "/api/v1/core/info"}, {Method: "GET", Path: "/api/v1/agents"}, {Method: "GET", Path: "/api/v1/groups"}, {Method: "GET", Path: "/api/v1/plugins"}, {Method: "GET", Path: "/api/v1/tasks"}, {Method: "GET", Path: "/api/v1/audit"}},
	})
	if err != nil {
		return err
	}
	defer host.Close()
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := host.Restore(); err != nil {
		log.Printf("not all Controller plugins restarted: %v", err)
	}
	svc := application.New(db, remote{agenthttp.New(10 * time.Second)})
	closeWorkers, err := svc.Start(ctx, *probe, func(err error) { log.Printf("Controller background operation: %v", err) })
	if err != nil {
		return err
	}
	defer closeWorkers()
	assets := web.Assets()
	if *noWeb {
		assets = nil
	}
	httpSrv := &http.Server{Handler: httpapi.New(svc, host, httpapi.BrowserLogin{Verify: admin.Verify, LoopbackOnly: defaultPassword}, machine, assets), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 25 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	scheme := "http"
	if tlsEnabled {
		scheme = "https"
	}
	log.Printf("OPENICE Controller listening on %s://%s", scheme, listener.Addr())
	go func() {
		if tlsEnabled {
			done <- httpSrv.ServeTLS(listener, *cert, *key)
		} else {
			done <- httpSrv.Serve(listener)
		}
	}()
	select {
	case err = <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		host.Cancel()
		if err = httpSrv.Shutdown(shutdown); err != nil {
			httpSrv.Close()
		}
		return err
	}
}

func secretFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		var secret [32]byte
		if _, err = rand.Read(secret[:]); err != nil {
			return "", err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return "", err
		}
		value := hex.EncodeToString(secret[:])
		_, writeErr := fmt.Fprintln(file, value)
		closeErr := file.Close()
		if writeErr != nil {
			return "", writeErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		return value, nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 128 {
		return "", fmt.Errorf("invalid key file %s", path)
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(bytes))
	if raw, e := hex.DecodeString(value); e != nil || len(raw) != 32 {
		return "", fmt.Errorf("invalid key file %s", path)
	}
	return value, nil
}

type remote struct{ *agenthttp.Client }

func target(n domain.Node) agenthttp.Target {
	return agenthttp.Target{Endpoint: n.Endpoint, Secret: n.Secret, CAPEM: n.CAPEM}
}
func (r remote) Validate(n domain.Node) error {
	err := agenthttp.ValidateTarget(target(n))
	if err == nil {
		return nil
	}
	var remote *agenthttp.Error
	if errors.As(err, &remote) {
		return fmt.Errorf("%w: %s", domain.ErrInvalid, errorMessage(remote))
	}
	return domain.ErrInvalid
}
func (r remote) Request(ctx context.Context, n domain.Node, method, path string, body json.RawMessage) (json.RawMessage, error) {
	result, err := r.Do(ctx, target(n), method, path, body)
	var remote *agenthttp.Error
	if errors.As(err, &remote) {
		return nil, &application.RemoteError{Code: remote.Code, Message: errorMessage(remote), Status: remote.Status, Uncertain: remote.MayHaveApplied}
	}
	return result, err
}
func errorMessage(e *agenthttp.Error) string {
	switch e.Code {
	case "INVALID_TARGET":
		return "请输入有效的 Agent HTTPS 地址（只包含域名和端口）"
	case "AUTH_FAILED":
		return "Agent 密钥格式不正确，或 Agent 拒绝了当前密钥"
	case "TLS_ERROR":
		return "Agent 的 TLS 证书校验失败，请检查主机名和 CA"
	case "OFFLINE":
		return "Agent 无法连接或请求超时"
	case "INCOMPATIBLE":
		return "Agent 返回了不兼容的响应"
	default:
		if e.Status > 0 {
			return fmt.Sprintf("Agent 拒绝了此操作（HTTP %d），请查看 Agent 日志", e.Status)
		}
		return "Agent 操作失败"
	}
}
