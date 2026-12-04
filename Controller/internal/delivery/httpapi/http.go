package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"time"

	"github.com/danvei233/OpenICE-controller/Controller/internal/application"
	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

type Plugins interface {
	Catalog() any
	Routes() any
	Functions() any
	Contracts() any
	Logs() any
	Scan() error
	Enable(string) error
	Disable(string, bool) error
	Config(string) (json.RawMessage, error)
	SetConfig(string, json.RawMessage) error
	SetRoute(string, string, string, bool) error
	Serve(string, http.ResponseWriter, *http.Request)
	ServeContract(http.ResponseWriter, *http.Request)
}
type Server struct {
	svc        *application.Service
	plugins    Plugins
	auth       *sessions
	loginRules BrowserLogin
	attempts   *loginAttempts
	validation *validator.Validate
	consoles   *application.ConsoleAccess
}

func New(svc *application.Service, pluginHost Plugins, login BrowserLogin, machineToken string, assets fs.FS) *gin.Engine {
	h := &Server{svc: svc, plugins: pluginHost, auth: newSessions(machineToken), loginRules: login, attempts: newLoginAttempts(), validation: validator.New(validator.WithRequiredStructEnabled()), consoles: application.NewConsoleAccess(svc)}
	router := gin.New()
	router.ContextWithFallback = true
	_ = router.SetTrustedProxies(nil)
	router.Use(gin.Recovery(), func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "same-origin")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		if c.Request.URL.Path == "/" || strings.HasPrefix(c.Request.URL.Path, "/api/") || strings.HasPrefix(c.Request.URL.Path, "/p/") || strings.HasPrefix(c.Request.URL.Path, "/c/") {
			c.Header("Cache-Control", "no-store")
		}
		c.Next()
	})
	router.GET("/healthz", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	api := router.Group("/api/v1")
	api.POST("/session", h.login)
	api.Use(h.auth.require)
	api.GET("/session", func(c *gin.Context) { c.JSON(200, gin.H{"authenticated": true}) })
	api.DELETE("/session", func(c *gin.Context) { h.auth.revoke(c); c.Status(204) })
	api.GET("/core/info", h.info)
	h.vmConsoleRoutes(router, api)
	api.GET("/agents", func(c *gin.Context) { data, err := h.svc.Nodes(c); output(c, 200, data, err) })
	api.POST("/agents", h.saveAgent)
	api.GET("/agents/:id", func(c *gin.Context) { data, err := h.svc.Node(c, c.Param("id")); output(c, 200, data, err) })
	api.PATCH("/agents/:id", h.saveAgent)
	api.DELETE("/agents/:id", func(c *gin.Context) { output(c, 204, nil, h.svc.DeleteNode(c, actor(c), c.Param("id"))) })
	for _, operation := range []string{"test", "sync"} {
		api.POST("/agents/:id/"+operation, func(c *gin.Context) {
			data, err := h.svc.Probe(c, c.Param("id"))
			if err == nil {
				err = h.svc.Record(c, actor(c), "agent."+operation, data.ID, data.Status)
			}
			output(c, 200, data, err)
		})
	}
	for _, name := range []string{"plugins", "routes", "functions", "contracts", "logs", "vms"} {
		api.GET("/agents/:id/"+name, func(c *gin.Context) { data, err := h.svc.RemoteRead(c, c.Param("id"), name, ""); raw(c, data, err) })
	}
	api.GET("/agents/:id/plugins/:pkg/config", func(c *gin.Context) {
		data, err := h.svc.RemoteRead(c, c.Param("id"), "config", c.Param("pkg"))
		raw(c, data, err)
	})
	for _, kind := range []string{"state", "route", "config"} {
		api.PUT("/agents/:id/plugins/:pkg/"+kind, func(c *gin.Context) { h.submit(c, "plugin."+kind, c.Param("pkg")) })
	}
	api.POST("/agents/:id/vms/:vm/power", func(c *gin.Context) { h.submit(c, "vm.power", c.Param("vm")) })
	api.GET("/groups", func(c *gin.Context) { data, err := h.svc.Groups(c); output(c, 200, data, err) })
	api.POST("/groups", h.saveGroup)
	api.PATCH("/groups/:id", h.saveGroup)
	api.DELETE("/groups/:id", func(c *gin.Context) { output(c, 204, nil, h.svc.DeleteGroup(c, actor(c), c.Param("id"))) })
	api.GET("/audit", func(c *gin.Context) { data, err := h.svc.AuditTrail(c); output(c, 200, data, err) })
	api.GET("/tasks", func(c *gin.Context) { data, err := h.svc.Tasks(c); output(c, 200, data, err) })
	api.GET("/tasks/:id", func(c *gin.Context) { data, err := h.svc.Task(c, c.Param("id")); output(c, 200, data, err) })
	if pluginHost != nil {
		h.localPlugins(api)
		router.Any("/p/:pkg/*path", h.auth.require, h.pluginRoute)
		router.Any("/c/*path", h.auth.require, h.pluginRoute)
	}
	if assets != nil {
		router.NoRoute(func(c *gin.Context) {
			if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
				c.Status(404)
				return
			}
			name := strings.TrimPrefix(c.Request.URL.Path, "/")
			if name == "" {
				name = "index.html"
			}
			if !fs.ValidPath(name) || path.Clean(name) != name {
				c.Status(404)
				return
			}
			entry, err := fs.Stat(assets, name)
			if err != nil || entry.IsDir() {
				c.Status(404)
				return
			}
			if name == "index.html" {
				c.Header("Cache-Control", "no-store")
			}
			if strings.HasPrefix(name, "assets/") {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			}
			// ServeContent avoids the /index.html redirect used by http.FileServer.
			f, err := assets.Open(name)
			if err != nil {
				c.Status(404)
				return
			}
			defer f.Close()
			data, ok := f.(io.ReadSeeker)
			if !ok {
				c.Status(500)
				return
			}
			http.ServeContent(c.Writer, c.Request, path.Base(name), time.Time{}, data)
		})
	}
	return router
}

func (h *Server) info(c *gin.Context) {
	c.JSON(200, gin.H{"id": 0, "name": "OPENICE Controller", "version": "0.1.0"})
}
func actor(c *gin.Context) string { return c.GetString("actor") }
func problem(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
func output(c *gin.Context, status int, data any, err error) {
	if err != nil {
		handleError(c, err)
		return
	}
	if status == 204 {
		c.Status(status)
		return
	}
	c.JSON(status, data)
}
func raw(c *gin.Context, data json.RawMessage, err error) {
	if err != nil {
		handleError(c, err)
		return
	}
	c.Data(200, "application/json; charset=utf-8", data)
}
func handleError(c *gin.Context, err error) {
	var remote *application.RemoteError
	switch {
	case errors.Is(err, domain.ErrInvalid):
		problem(c, 400, "INVALID_INPUT", strings.TrimPrefix(err.Error(), domain.ErrInvalid.Error()+": "))
	case errors.Is(err, domain.ErrMissing):
		problem(c, 404, "NOT_FOUND", "记录不存在")
	case errors.Is(err, domain.ErrConflict):
		problem(c, 409, "CONFLICT", strings.TrimPrefix(err.Error(), domain.ErrConflict.Error()+": "))
	case errors.As(err, &remote):
		status := http.StatusBadGateway
		switch remote.Code {
		case "CAPABILITY_UNSUPPORTED":
			status = 422
		case "INVALID_TARGET", "INVALID_REQUEST":
			status = 400
		case "OFFLINE":
			status = 503
		}
		problem(c, status, remote.Code, remote.Message)
	default:
		problem(c, 500, "INTERNAL", "主控操作失败，请查看服务日志")
	}
}
func body(c *gin.Context, limit int64) ([]byte, error) {
	b, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	if err != nil || !json.Valid(b) {
		return nil, domain.ErrInvalid
	}
	return b, nil
}
func (h *Server) read(c *gin.Context, value any, limit int64) bool {
	b, err := body(c, limit)
	if err != nil || json.Unmarshal(b, value) != nil || h.validation.Struct(value) != nil {
		problem(c, 400, "INVALID_INPUT", "请检查请求字段")
		return false
	}
	return true
}
func (h *Server) login(c *gin.Context) {
	if !sameOrigin(c.Request) || (h.loginRules.LoopbackOnly && !loopbackHost(c.Request.Host)) {
		problem(c, 403, "ORIGIN_REJECTED", "浏览器请求来源不匹配")
		return
	}
	var q struct {
		Username string `json:"username" validate:"required,max=64"`
		Password string `json:"password" validate:"required,max=256"`
	}
	if !h.read(c, &q, 2048) {
		return
	}
	if !h.attempts.allow(c.ClientIP(), time.Now()) {
		c.Header("Retry-After", "60")
		problem(c, 429, "LOGIN_RATE_LIMITED", "登录尝试过多，请稍后再试")
		return
	}
	select {
	case h.attempts.verifications <- struct{}{}:
		defer func() { <-h.attempts.verifications }()
	default:
		c.Header("Retry-After", "1")
		problem(c, 429, "LOGIN_BUSY", "登录请求繁忙，请稍后再试")
		return
	}
	if h.loginRules.Verify == nil || !h.loginRules.Verify(q.Username, q.Password) {
		problem(c, 401, "UNAUTHENTICATED", "账号或密码错误")
		return
	}
	if !h.auth.issue(c) {
		problem(c, 503, "SESSION_LIMIT", "当前会话数已满，请稍后再试")
		return
	}
	c.Status(204)
}
func (h *Server) saveAgent(c *gin.Context) {
	var q struct {
		Name     *string   `json:"name" validate:"omitempty,max=100"`
		Endpoint *string   `json:"endpoint" validate:"omitempty,max=500"`
		Secret   *string   `json:"secret" validate:"omitempty,max=128"`
		CAPEM    *string   `json:"ca_pem" validate:"omitempty,max=65536"`
		GroupID  *string   `json:"group_id" validate:"omitempty,max=50"`
		Tags     *[]string `json:"tags"`
	}
	if !h.read(c, &q, 75000) {
		return
	}
	data, err := h.svc.SaveNode(c, actor(c), c.Param("id"), application.NodeChange{Name: q.Name, Endpoint: q.Endpoint, Secret: q.Secret, CAPEM: q.CAPEM, GroupID: q.GroupID, Tags: q.Tags})
	status := 200
	if c.Param("id") == "" {
		status = 201
	}
	output(c, status, data, err)
}
func (h *Server) saveGroup(c *gin.Context) {
	var q struct {
		Name     *string `json:"name" validate:"omitempty,max=70"`
		ParentID *string `json:"parent_id" validate:"omitempty,max=50"`
	}
	if !h.read(c, &q, 2048) {
		return
	}
	data, err := h.svc.SaveGroup(c, actor(c), c.Param("id"), application.GroupChange{Name: q.Name, ParentID: q.ParentID})
	status := 200
	if c.Param("id") == "" {
		status = 201
	}
	output(c, status, data, err)
}

type pluginState struct {
	Enabled *bool `json:"enabled" validate:"required"`
	Cascade bool  `json:"cascade"`
}
type routeState struct {
	Method  string `json:"method" validate:"required,oneof=GET POST PUT PATCH DELETE HEAD OPTIONS"`
	Path    string `json:"path" validate:"required,max=1024"`
	Enabled *bool  `json:"enabled" validate:"required"`
}

func (h *Server) submit(c *gin.Context, kind, target string) {
	var payload json.RawMessage
	switch kind {
	case "plugin.state":
		var q pluginState
		if !h.read(c, &q, 2048) {
			return
		}
		payload, _ = json.Marshal(q)
	case "plugin.route":
		var q routeState
		if !h.read(c, &q, 4096) {
			return
		}
		payload, _ = json.Marshal(q)
	case "plugin.config":
		var err error
		payload, err = body(c, 65536)
		if err != nil {
			handleError(c, err)
			return
		}
	case "vm.power":
		var q struct {
			Action string `json:"action" validate:"required,oneof=start shutdown restart pause resume power_off"`
		}
		if !h.read(c, &q, 2048) {
			return
		}
		payload, _ = json.Marshal(q)
	}
	task, err := h.svc.Submit(c, actor(c), c.Param("id"), application.Operation{Kind: kind, Target: target, Body: payload})
	output(c, 202, task, err)
}

func (h *Server) localPlugins(api *gin.RouterGroup) {
	for name, data := range map[string]func() any{"plugins": h.plugins.Catalog, "routes": h.plugins.Routes, "functions": h.plugins.Functions, "contracts": h.plugins.Contracts, "logs": h.plugins.Logs} {
		api.GET("/"+name, func(c *gin.Context) { c.JSON(200, data()) })
	}
	api.POST("/plugins/rescan", func(c *gin.Context) { h.pluginResult(c, "controller.plugin.rescan", "local", h.plugins.Scan()) })
	api.PUT("/plugins/:pkg/state", func(c *gin.Context) {
		var q pluginState
		if !h.read(c, &q, 2048) {
			return
		}
		pkg := c.Param("pkg")
		var err error
		if *q.Enabled {
			err = h.plugins.Enable(pkg)
		} else {
			err = h.plugins.Disable(pkg, q.Cascade)
		}
		h.pluginResult(c, "controller.plugin.state", pkg, err)
	})
	api.PUT("/plugins/:pkg/route", func(c *gin.Context) {
		var q routeState
		if !h.read(c, &q, 4096) {
			return
		}
		pkg := c.Param("pkg")
		h.pluginResult(c, "controller.plugin.route", pkg, h.plugins.SetRoute(pkg, q.Method, q.Path, *q.Enabled))
	})
	api.GET("/plugins/:pkg/config", func(c *gin.Context) {
		data, err := h.plugins.Config(c.Param("pkg"))
		if err != nil {
			problem(c, 404, "PLUGIN_CONFIG_UNAVAILABLE", "插件配置不可用")
			return
		}
		raw(c, data, nil)
	})
	api.PUT("/plugins/:pkg/config", func(c *gin.Context) {
		data, err := body(c, 65536)
		if err != nil {
			handleError(c, err)
			return
		}
		pkg := c.Param("pkg")
		h.pluginResult(c, "controller.plugin.config", pkg, h.plugins.SetConfig(pkg, data))
	})
}
func (h *Server) pluginResult(c *gin.Context, action, target string, err error) {
	status := domain.Succeeded
	if err != nil {
		status = domain.Failed
	}
	if audit := h.svc.Record(c, actor(c), action, target, status); audit != nil {
		handleError(c, audit)
		return
	}
	if err != nil {
		message := err.Error()
		if len(message) > 1024 {
			message = "主控插件操作失败，请检查运行日志"
		}
		problem(c, 409, "PLUGIN_OPERATION_FAILED", message)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
func (h *Server) pluginRoute(c *gin.Context) {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	}
	req := c.Request.Clone(c.Request.Context())
	rec := httptest.NewRecorder()
	if pkg := c.Param("pkg"); pkg != "" {
		req.URL.Path = c.Param("path")
		req.URL.RawPath = ""
		req.RequestURI = req.URL.RequestURI()
		h.plugins.Serve(pkg, rec, req)
	} else {
		h.plugins.ServeContract(rec, req)
	}
	// Controller plugins publish JSON API responses. Active HTML is hosted separately from this admin origin.
	if rec.Body.Len() == 0 {
		c.Status(rec.Code)
		return
	}
	if !json.Valid(rec.Body.Bytes()) {
		if rec.Code >= 400 {
			problem(c, rec.Code, "PLUGIN_HTTP_ERROR", http.StatusText(rec.Code))
			return
		}
		problem(c, 502, "PLUGIN_RESPONSE_INVALID", "主控插件接口应返回 JSON")
		return
	}
	c.Data(rec.Code, "application/json; charset=utf-8", rec.Body.Bytes())
}
