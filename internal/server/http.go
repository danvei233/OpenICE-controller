package server

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"io"
	"io/fs"
	"net"
	"net/http"
	"openice/internal/auth"
	"openice/internal/bundle"
	"openice/internal/domain/plugin"
	rt "openice/internal/runtime"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Gate struct {
	mu                     sync.Mutex
	tickets, sessions      map[string]time.Time
	secret, origin, cookie string
}

func NewGate(secret, origin string) *Gate {
	return &Gate{tickets: map[string]time.Time{}, sessions: map[string]time.Time{}, secret: secret, origin: origin, cookie: "openice_" + auth.Random()[:12]}
}
func (g *Gate) prune() {
	now := time.Now()
	for _, m := range []map[string]time.Time{g.sessions, g.tickets} {
		for k, v := range m {
			if now.After(v) {
				delete(m, k)
			}
		}
	}
}

type Server struct {
	Manager  *rt.Manager
	Auth     *auth.Auth
	Gate     *Gate
	Debug    bool
	Shutdown func()
}

func problem(c *gin.Context, status int, e any) {
	c.AbortWithStatusJSON(status, gin.H{"error": fmt.Sprint(e)})
}
func result(c *gin.Context, v any, e error) {
	if e != nil {
		var conflict *plugin.ContractConflict
		if errors.As(e, &conflict) {
			c.JSON(409, gin.H{
				"error":     fmt.Sprintf("契约 %s 已由 %s 占用，请先停用该插件。", conflict.Contract, conflict.Owner),
				"code":      "contract_conflict",
				"contract":  conflict.Contract,
				"owner":     conflict.Owner,
				"candidate": conflict.Candidate,
			})
			return
		}
		n := 409
		if errors.Is(e, rt.ErrMissing) {
			n = 404
		}
		problem(c, n, e)
		return
	}
	c.JSON(200, v)
}
func (s *Server) Engine(local bool, assets fs.FS) *gin.Engine {
	g := gin.New()
	g.RedirectTrailingSlash = false
	g.RedirectFixedPath = false
	g.Use(gin.Recovery())
	g.SetTrustedProxies(nil)
	g.Use(func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		c.Next()
	})
	if local {
		gate := s.Gate
		g.Use(func(c *gin.Context) {
			if "http://"+c.Request.Host != gate.origin {
				problem(c, 403, "unexpected host")
				return
			}
			c.Header("Cache-Control", "no-store")
			c.Header("Content-Security-Policy", "default-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
			c.Next()
		})
		g.POST("/launch", func(c *gin.Context) {
			if subtle.ConstantTimeCompare([]byte(c.GetHeader("Authorization")), []byte("Bearer "+gate.secret)) != 1 {
				problem(c, 403, "invalid launcher")
				return
			}
			gate.mu.Lock()
			defer gate.mu.Unlock()
			gate.prune()
			t := auth.Random()
			gate.tickets[t] = time.Now().Add(time.Minute)
			c.JSON(200, gin.H{"ticket": t})
		})
		g.POST("/session", func(c *gin.Context) {
			if c.GetHeader("Origin") != gate.origin {
				problem(c, 403, "origin mismatch")
				return
			}
			var q struct {
				Ticket string `json:"ticket" binding:"required,len=64"`
			}
			if e := c.ShouldBindJSON(&q); e != nil {
				problem(c, 400, "invalid ticket")
				return
			}
			gate.mu.Lock()
			defer gate.mu.Unlock()
			gate.prune()
			if _, ok := gate.tickets[q.Ticket]; !ok {
				problem(c, 403, "ticket expired")
				return
			}
			delete(gate.tickets, q.Ticket)
			session := auth.Random()
			proof := auth.Random()
			gate.sessions[session+":"+proof] = time.Now().Add(12 * time.Hour)
			http.SetCookie(c.Writer, &http.Cookie{Name: gate.cookie + "_" + proof[:12], Value: session, Path: "/api/v1", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 43200})
			c.JSON(200, gin.H{"ok": true, "proof": proof})
		})
		s.presentationMedia(g)
		fileServer := http.FileServer(http.FS(assets))
		g.NoRoute(func(c *gin.Context) {
			if c.Request.Method != "GET" || strings.HasPrefix(c.Request.URL.Path, "/api/") {
				problem(c, 404, "not found")
				return
			}
			fileServer.ServeHTTP(c.Writer, c.Request)
		})
	} else {
		g.Use(func(c *gin.Context) {
			if s.Debug {
				host, _, err := net.SplitHostPort(c.Request.Host)
				if err != nil {
					host = c.Request.Host
				}
				scheme := "http"
				if c.Request.TLS != nil {
					scheme = "https"
				}
				origin, site := c.GetHeader("Origin"), c.GetHeader("Sec-Fetch-Site")
				if !net.ParseIP(host).IsLoopback() || (origin != "" && origin != scheme+"://"+c.Request.Host) || (site != "" && site != "none" && site != "same-origin") {
					problem(c, 403, "debug requires a local request")
					return
				}
				c.Next()
				return
			}
			b, e := io.ReadAll(c.Request.Body)
			if e != nil {
				problem(c, 413, "request too large")
				return
			}
			if e = s.Auth.Verify(c.GetHeader("apikey"), c.Request, b); e != nil {
				problem(c, 401, e)
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(b))
			c.Next()
		})
		g.Any("/p/:pkg/*path", func(c *gin.Context) {
			r := c.Request.Clone(c.Request.Context())
			r.URL.Path = c.Param("path")
			r.URL.RawPath = ""
			s.Manager.Serve(c.Param("pkg"), c.Writer, r)
		})
		g.Any("/c/*path", func(c *gin.Context) {
			s.Manager.ServeContract(c.Writer, c.Request)
		})
	}
	api := g.Group("/api/v1")
	if local {
		api.Use(func(c *gin.Context) {
			gate := s.Gate
			proof := c.GetHeader("X-Openice-Session")
			if len(proof) != 64 {
				problem(c, 401, "missing controller session")
				return
			}
			cookie, e := c.Cookie(gate.cookie + "_" + proof[:12])
			gate.mu.Lock()
			exp := gate.sessions[cookie+":"+proof]
			gate.mu.Unlock()
			if e != nil || !time.Now().Before(exp) {
				problem(c, 401, "open the controller from OPENICE to establish a session")
				return
			}
			if c.Request.Method != "GET" && c.GetHeader("Origin") != gate.origin {
				problem(c, 403, "origin mismatch")
				return
			}
			c.Next()
		})
	}
	m := s.Manager
	s.presentationAPI(api, local)
	api.GET("/status", func(c *gin.Context) {
		c.JSON(200, gin.H{"debug": s.Debug, "platform": runtime.GOOS + "/" + runtime.GOARCH, "version": rt.CoreManifest.Version})
	})
	api.GET("/plugins", func(c *gin.Context) { c.JSON(200, m.Catalog()) })
	api.GET("/contracts", func(c *gin.Context) { c.JSON(200, m.Contracts()) })
	api.PUT("/contracts/:name", func(c *gin.Context) {
		var contract bundle.Contract
		if err := c.ShouldBindJSON(&contract); err != nil {
			problem(c, 400, err)
			return
		}
		if contract.Name != "" && contract.Name != c.Param("name") {
			problem(c, 400, "contract name differs from path")
			return
		}
		contract.Name = c.Param("name")
		result(c, gin.H{"ok": true}, m.SetContract(contract))
	})
	api.DELETE("/contracts/:name", func(c *gin.Context) {
		result(c, gin.H{"ok": true}, m.DeleteContract(c.Param("name")))
	})
	api.GET("/plugins/:pkg", func(c *gin.Context) { o, e := m.Get(c.Param("pkg")); result(c, o, e) })
	api.GET("/routes", func(c *gin.Context) { c.JSON(200, m.Routes()) })
	api.GET("/functions", func(c *gin.Context) { c.JSON(200, m.Functions()) })
	api.PUT("/plugins/:pkg/state", func(c *gin.Context) {
		var q struct {
			Enabled *bool `json:"enabled" binding:"required"`
			Cascade bool  `json:"cascade"`
		}
		if e := c.ShouldBindJSON(&q); e != nil {
			problem(c, 400, e)
			return
		}
		p := c.Param("pkg")
		var e error
		if *q.Enabled {
			e = m.Enable(p)
		} else {
			e = m.Disable(p, q.Cascade)
		}
		result(c, gin.H{"ok": true}, e)
	})
	api.PUT("/plugins/:pkg/route", func(c *gin.Context) {
		var q struct {
			Enabled *bool  `json:"enabled" binding:"required"`
			Method  string `json:"method" binding:"required"`
			Path    string `json:"path" binding:"required"`
		}
		if e := c.ShouldBindJSON(&q); e != nil {
			problem(c, 400, e)
			return
		}
		result(c, gin.H{"ok": true}, m.SetRoute(c.Param("pkg"), q.Method, q.Path, *q.Enabled))
	})
	api.GET("/plugins/:pkg/config", func(c *gin.Context) { v, e := m.Config(c.Param("pkg")); result(c, v, e) })
	api.PUT("/plugins/:pkg/config", func(c *gin.Context) {
		b, e := io.ReadAll(io.LimitReader(c.Request.Body, 65537))
		if e == nil {
			e = m.SetConfig(c.Param("pkg"), b)
		}
		var issue *rt.ConfigError
		if errors.As(e, &issue) {
			invalidConfig(c, issue)
			return
		}
		result(c, gin.H{"ok": true}, e)
	})
	api.GET("/logs", func(c *gin.Context) { c.JSON(200, m.Log.Tail()) })
	api.GET("/events", func(c *gin.Context) {
		ch, stop := m.Log.Subscribe()
		defer stop()
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		c.Header("Content-Type", "text/event-stream")
		c.Writer.Write([]byte(": connected\n\n"))
		c.Writer.Flush()
		for {
			select {
			case <-c.Request.Context().Done():
				return
			case <-tick.C:
				c.Writer.Write([]byte(": keepalive\n\n"))
			case ev := <-ch:
				b, _ := json.Marshal(ev)
				fmt.Fprintf(c.Writer, "event: log\ndata: %s\n\n", b)
			}
			c.Writer.Flush()
		}
	})
	api.POST("/rescan", func(c *gin.Context) { result(c, gin.H{"ok": true}, m.Scan()) })
	api.POST("/command", func(c *gin.Context) {
		var q struct {
			Command string `json:"command" binding:"required,max=1024"`
		}
		if e := c.ShouldBindJSON(&q); e != nil {
			problem(c, 400, e)
			return
		}
		msg, e := command(m, q.Command)
		result(c, gin.H{"message": msg}, e)
	})
	api.POST("/shutdown", func(c *gin.Context) { c.JSON(202, gin.H{"message": "stopping runtime"}); go s.Shutdown() })
	return g
}
func command(m *rt.Manager, line string) (string, error) {
	w := strings.Fields(line)
	if len(w) == 1 {
		switch w[0] {
		case "help":
			return "help · status · plugins · rescan · plugin enable <pkg> · plugin disable <pkg> [--cascade] · route enable|disable <pkg> <METHOD> <path>", nil
		case "status":
			return fmt.Sprintf("runtime online · %d plugins", len(m.Catalog())), nil
		case "plugins":
			var lines []string
			for _, p := range m.Catalog() {
				lines = append(lines, p.Package+"  "+p.Status)
			}
			return strings.Join(lines, "\n"), nil
		case "rescan":
			return "catalog refreshed", m.Scan()
		}
	}
	if len(w) == 3 && w[0] == "plugin" && w[1] == "enable" {
		return "enabled " + w[2], m.Enable(w[2])
	}
	if (len(w) == 3 || (len(w) == 4 && w[3] == "--cascade")) && w[0] == "plugin" && w[1] == "disable" {
		return "disabled " + w[2], m.Disable(w[2], len(w) == 4)
	}
	if len(w) == 5 && w[0] == "route" && (w[1] == "enable" || w[1] == "disable") {
		return "updated " + w[3] + " " + w[4], m.SetRoute(w[2], strings.ToUpper(w[3]), w[4], w[1] == "enable")
	}
	return "", errors.New("unknown OPENICE command; type help")
}
