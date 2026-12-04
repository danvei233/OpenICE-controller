package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const sessionCookie = "openice_controller"

type BrowserLogin struct {
	Verify       func(username, password string) bool
	LoopbackOnly bool
}

type sessions struct {
	machine [32]byte
	mu      sync.Mutex
	entries map[[32]byte]time.Time
}

func newSessions(machine string) *sessions {
	return &sessions{machine: sha256.Sum256([]byte(machine)), entries: map[[32]byte]time.Time{}}
}
func constantToken(token string, expected [32]byte) bool {
	if len(token) != 64 {
		return false
	}
	seen := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(seen[:], expected[:]) == 1
}
func sameOrigin(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin == nil || origin.User != nil || origin.Host == "" || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	proto := "http"
	if r.TLS != nil {
		proto = "https"
	}
	return origin.Scheme == proto && strings.EqualFold(origin.Host, r.Host)
}
func loopbackHost(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.EqualFold(host, "localhost") || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

func (s *sessions) issue(c *gin.Context) bool {
	key := rand.Text()
	now := time.Now()
	expires := now.Add(8 * time.Hour)
	s.mu.Lock()
	for stored, entry := range s.entries {
		if !entry.After(now) {
			delete(s.entries, stored)
		}
	}
	if len(s.entries) >= 256 {
		s.mu.Unlock()
		return false
	}
	s.entries[sha256.Sum256([]byte(key))] = expires
	s.mu.Unlock()
	http.SetCookie(c.Writer, &http.Cookie{Name: sessionCookie, Value: key, Path: "/", HttpOnly: true, Secure: c.Request.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: int(8 * time.Hour / time.Second)})
	return true
}

type loginWindow struct {
	expires time.Time
	count   int
}

type loginAttempts struct {
	mu            sync.Mutex
	lastCleanup   time.Time
	addresses     map[string]loginWindow
	verifications chan struct{}
}

func newLoginAttempts() *loginAttempts {
	return &loginAttempts{addresses: make(map[string]loginWindow), verifications: make(chan struct{}, 4)}
}

func (a *loginAttempts) allow(address string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if now.Sub(a.lastCleanup) >= time.Minute {
		for ip, window := range a.addresses {
			if !now.Before(window.expires) {
				delete(a.addresses, ip)
			}
		}
		a.lastCleanup = now
	}
	window, exists := a.addresses[address]
	if !exists && len(a.addresses) >= 2048 {
		return false
	}
	if !now.Before(window.expires) {
		window = loginWindow{expires: now.Add(time.Minute)}
	}
	if window.count >= 12 {
		return false
	}
	window.count++
	a.addresses[address] = window
	return true
}
func (s *sessions) actor(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") && constantToken(strings.TrimPrefix(auth, "Bearer "), s.machine) {
		return "api"
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || len(cookie.Value) < 26 || len(cookie.Value) > 128 {
		return ""
	}
	digest := sha256.Sum256([]byte(cookie.Value))
	s.mu.Lock()
	expires := s.entries[digest]
	s.mu.Unlock()
	if !expires.After(time.Now()) {
		return ""
	}
	return "admin"
}
func (s *sessions) revoke(c *gin.Context) {
	if cookie, err := c.Request.Cookie(sessionCookie); err == nil {
		s.mu.Lock()
		delete(s.entries, sha256.Sum256([]byte(cookie.Value)))
		s.mu.Unlock()
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: sessionCookie, Path: "/", HttpOnly: true, Secure: c.Request.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}
func (s *sessions) require(c *gin.Context) {
	actor := s.actor(c.Request)
	if actor == "" {
		problem(c, 401, "UNAUTHENTICATED", "请先登录主控")
		c.Abort()
		return
	}
	if actor == "admin" && c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && !sameOrigin(c.Request) {
		problem(c, 403, "ORIGIN_REJECTED", "浏览器请求来源不匹配")
		c.Abort()
		return
	}
	c.Set("actor", actor)
	c.Next()
}
