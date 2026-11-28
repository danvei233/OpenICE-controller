package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Masterminds/semver/v3"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"io"
	"net/http"
	"openice/internal/bundle"
	"openice/internal/sandbox"
	"openice/sdk"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const Core = "core"

var ErrMissing = errors.New("plugin not found")

type record struct {
	ID              uint
	Package         string `gorm:"uniqueIndex"`
	Enabled         bool
	Config          string
	Switches        string
	ApprovedArchive string
}
type routeView struct {
	sdk.Route
	Enabled bool `json:"enabled"`
}
type View struct {
	sdk.Manifest
	ID      uint        `json:"id"`
	Status  string      `json:"status"`
	Enabled bool        `json:"enabled"`
	Error   string      `json:"error,omitempty"`
	Routes  []routeView `json:"routes"`
}
type active struct {
	proc          *sandbox.Process
	peer          sdk.Peer
	router        *gin.Engine
	archiveDigest string
}
type entry struct {
	archive        bundle.Archive
	record         record
	off            map[string]bool
	active         *active
	status, reason string
}
type Manager struct {
	Root   string
	DB     *gorm.DB
	Log    *Log
	cs     bundle.Contracts
	mu     sync.RWMutex
	op     sync.Mutex
	items  map[string]*entry
	ctx    context.Context
	cancel context.CancelFunc
}

var CoreManifest = sdk.Manifest{Package: Core, Name: "OPENICE", Version: "1.0.0", Author: "OPENICE", Description: "插件运行时与管理 API", Types: []string{"plugin"}, Dependencies: map[string]string{}, Functions: []sdk.Function{{Name: "info", Input: "{}", Output: "Manifest"}}, Routes: []sdk.Route{{Method: "GET", Path: "/info"}, {Method: "GET", Path: "/api/v1/status"}, {Method: "GET", Path: "/api/v1/plugins"}, {Method: "GET", Path: "/api/v1/plugins/:pkg"}, {Method: "PUT", Path: "/api/v1/plugins/:pkg/state"}, {Method: "PUT", Path: "/api/v1/plugins/:pkg/route"}, {Method: "GET", Path: "/api/v1/plugins/:pkg/config"}, {Method: "PUT", Path: "/api/v1/plugins/:pkg/config"}, {Method: "GET", Path: "/api/v1/routes"}, {Method: "GET", Path: "/api/v1/functions"}, {Method: "GET", Path: "/api/v1/logs"}, {Method: "GET", Path: "/api/v1/events"}, {Method: "POST", Path: "/api/v1/command"}, {Method: "POST", Path: "/api/v1/rescan"}, {Method: "POST", Path: "/api/v1/shutdown"}}}

func Open(root string) (*Manager, error) {
	root, e := filepath.Abs(root)
	if e != nil {
		return nil, e
	}
	for _, p := range []string{"data/db/core", "plugin", "data/cache", "data/log"} {
		if e = os.MkdirAll(filepath.Join(root, p), 0700); e != nil {
			return nil, e
		}
	}
	c, e := bundle.LoadContracts(filepath.Join(root, "Interface"))
	if e != nil {
		return nil, e
	}
	db, e := gorm.Open(sqlite.Open(filepath.ToSlash(filepath.Join(root, "data/db/core/main.sqlite"))+"?_pragma=busy_timeout(5000)"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		return nil, e
	}
	sq, e := db.DB()
	if e != nil {
		return nil, e
	}
	sq.SetMaxOpenConns(1)
	if e = db.AutoMigrate(&record{}); e != nil {
		sq.Close()
		return nil, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{Root: root, cs: c, DB: db, Log: NewLog(filepath.Join(root, "data/log")), ctx: ctx, cancel: cancel, items: map[string]*entry{Core: {archive: bundle.Archive{Manifest: CoreManifest}, record: record{Enabled: true, Config: "{}"}, off: map[string]bool{}, status: "running"}}}
	if e = m.Scan(); e != nil {
		sq.Close()
		cancel()
		return nil, e
	}
	return m, nil
}
func (m *Manager) Scan() error {
	m.op.Lock()
	defer m.op.Unlock()
	if e := m.ctx.Err(); e != nil {
		return e
	}
	files, e := filepath.Glob(filepath.Join(m.Root, "plugin", "*.zip"))
	if e != nil {
		return e
	}
	found := map[string]bundle.Archive{}
	dups := map[string]bool{}
	for _, f := range files {
		if e = m.ctx.Err(); e != nil {
			return e
		}
		a, e := bundle.Scan(f, m.cs)
		if e != nil {
			m.Log.Write(Core, "warn", filepath.Base(f)+": "+e.Error())
			continue
		}
		p := a.Manifest.Package
		if _, ok := found[p]; ok {
			dups[p] = true
		}
		found[p] = a
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for p, v := range m.items {
		if p != Core && v.active == nil {
			if _, ok := found[p]; !ok {
				delete(m.items, p)
			}
		}
	}
	for p, a := range found {
		v := m.items[p]
		if v != nil && v.active != nil {
			continue
		}
		var r record
		if e = m.DB.Where("package = ?", p).Attrs(record{Package: p, Config: "{}", Switches: "{}"}).FirstOrCreate(&r).Error; e != nil {
			return e
		}
		off := map[string]bool{}
		if e = json.Unmarshal([]byte(r.Switches), &off); e != nil {
			return e
		}
		v = &entry{archive: a, record: r, off: off, status: "disabled"}
		if dups[p] {
			v.status = "invalid"
			v.reason = "multiple bundles declare " + p
		}
		m.items[p] = v
	}
	return nil
}
func view(v *entry) View {
	o := View{Manifest: v.archive.Manifest, ID: v.record.ID, Status: v.status, Error: v.reason, Enabled: v.record.Enabled, Routes: []routeView{}}
	for _, r := range v.archive.Manifest.Routes {
		o.Routes = append(o.Routes, routeView{r, !v.off[r.Method+" "+r.Path]})
	}
	return o
}
func (m *Manager) Catalog() []View {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]View, 0, len(m.items))
	for _, v := range m.items {
		out = append(out, view(v))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func (m *Manager) Get(p string) (View, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if v := m.items[p]; v != nil {
		return view(v), nil
	}
	return View{}, ErrMissing
}
func (m *Manager) plan(p string) ([]*entry, error) {
	seen := map[string]int{}
	var order []*entry
	var visit func(string) error
	visit = func(p string) error {
		if seen[p] == 1 {
			return fmt.Errorf("dependency cycle at %s", p)
		}
		if seen[p] == 2 {
			return nil
		}
		v := m.items[p]
		if v == nil {
			return fmt.Errorf("%s: %w", p, ErrMissing)
		}
		if v.status == "invalid" {
			return errors.New(v.reason)
		}
		if v.active != nil || p == Core {
			return nil
		}
		seen[p] = 1
		keys := []string{}
		for d := range v.archive.Manifest.Dependencies {
			keys = append(keys, d)
		}
		sort.Strings(keys)
		for _, d := range keys {
			dep := m.items[d]
			if dep == nil {
				return fmt.Errorf("missing dependency: %s", d)
			}
			c, e := semver.NewConstraint(v.archive.Manifest.Dependencies[d])
			ver, ee := semver.StrictNewVersion(dep.archive.Manifest.Version)
			if e != nil || ee != nil || !c.Check(ver) {
				return fmt.Errorf("%s: incompatible dependency %s", p, d)
			}
			if e = visit(d); e != nil {
				return e
			}
		}
		seen[p] = 2
		order = append(order, v)
		return nil
	}
	e := visit(p)
	return order, e
}
func canonical(m sdk.Manifest) string {
	m.Routes = append([]sdk.Route{}, m.Routes...)
	m.Functions = append([]sdk.Function{}, m.Functions...)
	m.Types = append([]string{}, m.Types...)
	if m.Dependencies == nil {
		m.Dependencies = map[string]string{}
	}
	sort.Strings(m.Types)
	sort.Slice(m.Routes, func(i, j int) bool {
		return m.Routes[i].Method+" "+m.Routes[i].Path < m.Routes[j].Method+" "+m.Routes[j].Path
	})
	sort.Slice(m.Functions, func(i, j int) bool { return m.Functions[i].Name < m.Functions[j].Name })
	b, _ := json.Marshal(m)
	return string(b)
}
func (m *Manager) Enable(p string) error {
	return m.enable(p, false)
}
func (m *Manager) enable(p string, restore bool) error {
	m.op.Lock()
	defer m.op.Unlock()
	m.mu.RLock()
	if e := m.ctx.Err(); e != nil {
		m.mu.RUnlock()
		return e
	}
	order, e := m.plan(p)
	m.mu.RUnlock()
	if e != nil {
		m.fail(p, e)
		return e
	}
	var started []*entry
	rollback := func(e error) error {
		for i := len(started) - 1; i >= 0; i-- {
			m.stop(started[i], "disabled", "")
		}
		m.fail(p, e)
		return e
	}
	for _, v := range order {
		if e = m.ctx.Err(); e != nil {
			return rollback(e)
		}
		if e = m.start(v, restore); e != nil {
			m.fail(v.record.Package, e)
			return rollback(e)
		}
		started = append(started, v)
	}
	e = m.DB.WithContext(m.ctx).Transaction(func(tx *gorm.DB) error {
		for _, v := range started {
			if e := tx.Model(&record{}).Where("id = ?", v.record.ID).Updates(map[string]any{"enabled": true, "approved_archive": v.active.archiveDigest}).Error; e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		return rollback(e)
	}
	m.mu.Lock()
	for _, v := range started {
		v.record.Enabled = true
		v.record.ApprovedArchive = v.active.archiveDigest
	}
	m.mu.Unlock()
	return nil
}
func (m *Manager) fail(p string, e error) {
	m.mu.Lock()
	if v := m.items[p]; v != nil && v.status != "invalid" {
		v.status = "error"
		v.reason = e.Error()
	}
	m.mu.Unlock()
	m.Log.Write(Core, "error", p+": "+e.Error())
}
func (m *Manager) start(v *entry, restore bool) (err error) {
	manifest := v.archive.Manifest
	p := manifest.Package
	router := gin.New()
	router.RedirectFixedPath = false
	router.RedirectTrailingSlash = false
	func() {
		defer func() {
			if x := recover(); x != nil {
				err = fmt.Errorf("route conflict: %v", x)
			}
		}()
		for _, r := range manifest.Routes {
			r := r
			router.Handle(r.Method, r.Path, func(c *gin.Context) { m.forward(c, p, r) })
		}
	}()
	if err != nil {
		return err
	}
	bin, digest, e := v.archive.Extract(filepath.Join(m.Root, "data/cache"), m.cs)
	if e != nil {
		return e
	}
	hash := filepath.Base(filepath.Dir(bin))
	if restore && (!v.record.Enabled || v.record.ApprovedArchive != hash) {
		return fmt.Errorf("%s: archive changed; enable explicitly to approve this version", p)
	}
	proc, e := sandbox.Start(m.ctx, sandbox.Config{ID: p, Executable: bin, DataDir: filepath.Join(m.Root, "data/db", p), SHA256: digest, Stderr: pluginStderr{m.Log, p}})
	if e != nil {
		return e
	}
	ok := false
	defer func() {
		if !ok {
			proc.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
	defer cancel()
	peer, e := sdk.Connect(ctx, proc.Conn)
	if e != nil {
		return e
	}
	defer func() {
		if !ok {
			if c, canClose := peer.(io.Closer); canClose {
				c.Close()
			}
		}
	}()
	actual, e := peer.Init(ctx, func(ctx context.Context, op string, body json.RawMessage) (any, error) {
		return m.callback(ctx, p, op, body)
	})
	if e != nil {
		return e
	}
	if canonical(actual) != canonical(manifest) {
		return errors.New("registration differs from manifest")
	}
	a := &active{proc, peer, router, hash}
	m.mu.Lock()
	v.active = a
	v.status = "running"
	v.reason = ""
	m.mu.Unlock()
	ok = true
	m.Log.Write(p, "info", "plugin started")
	go func() {
		e := proc.Wait()
		m.op.Lock()
		defer m.op.Unlock()
		if m.ctx.Err() != nil {
			return
		}
		m.mu.RLock()
		still := v.active == a
		m.mu.RUnlock()
		if still {
			why := fmt.Sprintf("plugin process exited: %v", e)
			for _, dep := range m.users(p) {
				m.stop(dep, "blocked", "dependency offline: "+p)
			}
			m.stop(v, "error", why)
			m.Log.Write(p, "error", why)
		}
	}()
	return nil
}
func (m *Manager) stop(v *entry, status, why string) {
	m.mu.Lock()
	a := v.active
	v.active = nil
	v.status = status
	v.reason = why
	m.mu.Unlock()
	if a != nil {
		if c, ok := a.peer.(io.Closer); ok {
			c.Close()
		}
		a.proc.Close()
		m.Log.Write(v.record.Package, "info", "plugin stopped")
	}
}
func (m *Manager) users(p string) []*entry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	seen := map[string]bool{p: true}
	var out []*entry
	var walk func(string)
	walk = func(p string) {
		for name, v := range m.items {
			if _, ok := v.archive.Manifest.Dependencies[p]; ok && !seen[name] && (v.active != nil || v.record.Enabled) {
				seen[name] = true
				walk(name)
				out = append(out, v)
			}
		}
	}
	walk(p)
	return out
}
func (m *Manager) Disable(p string, cascade bool) error {
	m.op.Lock()
	defer m.op.Unlock()
	if e := m.ctx.Err(); e != nil {
		return e
	}
	v := m.items[p]
	if v == nil {
		return ErrMissing
	}
	if p == Core {
		return errors.New("use shutdown for the runtime")
	}
	users := m.users(p)
	if len(users) > 0 && !cascade {
		names := []string{}
		for _, u := range users {
			names = append(names, u.record.Package)
		}
		return fmt.Errorf("active dependents: %s", strings.Join(names, ", "))
	}
	all := append(users, v)
	e := m.DB.Transaction(func(tx *gorm.DB) error {
		for _, u := range all {
			if e := tx.Model(&record{}).Where("id = ?", u.record.ID).Update("enabled", false).Error; e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		return e
	}
	for _, u := range all {
		m.mu.Lock()
		u.record.Enabled = false
		m.mu.Unlock()
		m.stop(u, "disabled", "")
	}
	return nil
}
func (m *Manager) Restore() {
	for _, v := range m.Catalog() {
		if m.ctx.Err() != nil {
			return
		}
		if v.Enabled && v.Package != Core {
			_ = m.enable(v.Package, true)
		}
	}
}

// Cancel interrupts plugin handshakes, calls and process lifetimes even when
// another lifecycle operation is holding op. Close then joins cleanup.
func (m *Manager) Cancel() { m.cancel() }
func (m *Manager) Close() {
	m.Cancel()
	m.op.Lock()
	defer m.op.Unlock()
	for _, v := range m.items {
		if v.active != nil {
			m.stop(v, "stopped", "")
		}
	}
	db, _ := m.DB.DB()
	db.Close()
}
func (m *Manager) Config(p string) (json.RawMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v := m.items[p]
	if v == nil {
		return nil, ErrMissing
	}
	return json.RawMessage(v.record.Config), nil
}
func (m *Manager) SetConfig(p string, b json.RawMessage) error {
	var obj map[string]any
	if len(b) > 65536 || json.Unmarshal(b, &obj) != nil || obj == nil {
		return errors.New("config must be a JSON object up to 64 KiB")
	}
	m.op.Lock()
	defer m.op.Unlock()
	if e := m.ctx.Err(); e != nil {
		return e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.items[p]
	if v == nil {
		return ErrMissing
	}
	if p == Core {
		return errors.New("configure core using serve flags")
	}
	if e := m.DB.Model(&record{}).Where("id = ?", v.record.ID).Update("config", string(b)).Error; e != nil {
		return e
	}
	v.record.Config = string(b)
	return nil
}
func (m *Manager) SetRoute(p, method, path string, on bool) error {
	m.op.Lock()
	defer m.op.Unlock()
	if e := m.ctx.Err(); e != nil {
		return e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.items[p]
	if v == nil {
		return ErrMissing
	}
	if p == Core {
		return errors.New("core management routes are permanent")
	}
	for _, r := range v.archive.Manifest.Routes {
		if r.Method == method && r.Path == path {
			k := method + " " + path
			next := map[string]bool{}
			for k, v := range v.off {
				next[k] = v
			}
			if on {
				delete(next, k)
			} else {
				next[k] = true
			}
			b, _ := json.Marshal(next)
			if e := m.DB.Model(&record{}).Where("id = ?", v.record.ID).Update("switches", string(b)).Error; e != nil {
				return e
			}
			v.off = next
			return nil
		}
	}
	return errors.New("unknown route")
}
func (m *Manager) callback(ctx context.Context, p, op string, b json.RawMessage) (any, error) {
	switch op {
	case "catalog":
		return m.Catalog(), nil
	case "config":
		return m.Config(p)
	case "log":
		var l struct{ Level, Message string }
		if e := json.Unmarshal(b, &l); e != nil {
			return nil, e
		}
		m.Log.Write(p, l.Level, l.Message)
		return map[string]bool{"ok": true}, nil
	case "call":
		var q struct {
			Package, Function string
			Input             json.RawMessage
		}
		if e := json.Unmarshal(b, &q); e != nil {
			return nil, e
		}
		m.mu.RLock()
		src := m.items[p]
		dst := m.items[q.Package]
		if src == nil || dst == nil {
			m.mu.RUnlock()
			return nil, ErrMissing
		}
		_, allowed := src.archive.Manifest.Dependencies[q.Package]
		known := false
		for _, fn := range dst.archive.Manifest.Functions {
			known = known || fn.Name == q.Function
		}
		a := dst.active
		m.mu.RUnlock()
		if allowed && q.Package == Core && q.Function == "info" {
			return CoreManifest, nil
		}
		if !allowed || !known || a == nil {
			return nil, errors.New("dependency function unavailable or undeclared")
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return a.peer.Call(ctx, q.Function, q.Input)
	default:
		return nil, errors.New("unknown host operation")
	}
}
func (m *Manager) Serve(p string, w http.ResponseWriter, r *http.Request) {
	m.mu.RLock()
	v := m.items[p]
	var a *active
	if v != nil {
		a = v.active
	}
	m.mu.RUnlock()
	if v == nil {
		http.NotFound(w, r)
		return
	}
	if p == Core && r.Method == "GET" && r.URL.Path == "/info" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(CoreManifest)
		return
	}
	if a == nil {
		http.Error(w, "plugin offline", 503)
		return
	}
	a.router.ServeHTTP(w, r)
}
func (m *Manager) forward(c *gin.Context, p string, r sdk.Route) {
	m.mu.RLock()
	v := m.items[p]
	if v == nil {
		m.mu.RUnlock()
		c.AbortWithStatus(404)
		return
	}
	a := v.active
	off := v.off[r.Method+" "+r.Path]
	m.mu.RUnlock()
	if off || a == nil {
		c.AbortWithStatus(503)
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20))
	if e != nil {
		c.AbortWithStatus(413)
		return
	}
	hdr := c.Request.Header.Clone()
	for _, n := range []string{"Apikey", "Authorization", "Cookie", "Proxy-Authorization", "Connection", "Transfer-Encoding", "Upgrade", "Forwarded", "X-Forwarded-For", "Origin", "Referer"} {
		hdr.Del(n)
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	res, e := a.peer.HTTP(ctx, sdk.Request{Method: r.Method, URI: c.Request.URL.RequestURI(), Header: hdr, Body: b})
	if e != nil || res.Status < 200 || res.Status > 599 {
		c.JSON(502, gin.H{"error": "plugin request failed"})
		return
	}
	for _, n := range []string{"Content-Type", "Content-Language", "Content-Disposition", "Cache-Control", "ETag", "Last-Modified"} {
		for _, v := range res.Header.Values(n) {
			if !strings.ContainsAny(v, "\r\n") {
				c.Writer.Header().Add(n, v)
			}
		}
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Status(res.Status)
	_, _ = c.Writer.Write(res.Body)
}
