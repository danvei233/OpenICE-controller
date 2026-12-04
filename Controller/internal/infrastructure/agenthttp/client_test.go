package agenthttp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

const (
	testKey      = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testEndpoint = "https://agent.example"
)

func TestSignsExactRequestOverVerifiedHTTPS(t *testing.T) {
	const path = "/api/v1/plugins/example.%73ample/config?scope=a%2Fb&item=1&item=2&label=a+b"
	body := json.RawMessage(`{ "enabled": true, "name":"配置" }`)
	nonces := make(chan string, 2)
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, err := io.ReadAll(r.Body)
		if err != nil || string(gotBody) != string(body) || r.Method != http.MethodPut || r.RequestURI != path {
			t.Errorf("request = %s %s %q (read: %v)", r.Method, r.RequestURI, gotBody, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
			t.Error("unexpected request header")
		}
		id, err := verifiedNonce(r.Header.Get("apikey"), r, gotBody)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		nonces <- id
		if requests.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(server.Close)
	c := New(time.Second)
	for _, want := range []string{`{"ok":true}`, `null`} {
		got, err := c.Do(context.Background(), testTarget(server), http.MethodPut, path, body)
		if err != nil || string(got) != want {
			t.Fatalf("response = %q, %v; want %s", got, err, want)
		}
	}
	if <-nonces == <-nonces {
		t.Fatal("request reused an authentication token")
	}
}

func TestWrongKeyAndUntrustedTLSHaveDifferentCodes(t *testing.T) {
	var requests atomic.Int32
	rejectedToken := make(chan string, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		token := r.Header.Get("apikey")
		if _, err := verifiedNonce(token, r, nil); err != nil {
			rejectedToken <- token
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, `{"error":%q}`, token)
			return
		}
		io.WriteString(w, `{"version":"1.0.0"}`)
	}))
	t.Cleanup(server.Close)
	c := New(time.Second)
	target := testTarget(server)
	target.CAPEM = ""
	_, err := c.Do(context.Background(), target, http.MethodGet, "/api/v1/status", nil)
	requireError(t, err, "TLS_ERROR", 0, false)
	if requests.Load() != 0 {
		t.Fatal("untrusted HTTPS received the request")
	}

	target = testTarget(server)
	origin, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	target.Endpoint = "https://localhost:" + origin.Port()
	_, err = c.Do(context.Background(), target, http.MethodGet, "/api/v1/status", nil)
	requireError(t, err, "TLS_ERROR", 0, false)
	if requests.Load() != 0 {
		t.Fatal("HTTPS request reached a certificate for a different hostname")
	}

	target = testTarget(server)
	target.Secret = strings.Repeat("f", 64)
	got, err := c.Do(context.Background(), target, http.MethodGet, "/api/v1/status", nil)
	requireError(t, err, "AUTH_FAILED", http.StatusUnauthorized, false)
	if got != nil || strings.Contains(err.Error(), target.Secret) || requests.Load() != 1 || strings.Contains(err.Error(), <-rejectedToken) {
		t.Fatal("wrong-key request leaked credential data or missed the Agent")
	}
}

func TestDoesNotFollowRedirectOrRepeatMutation(t *testing.T) {
	var final atomic.Int32
	destination := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		final.Add(1)
		io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(destination.Close)
	for _, location := range []string{destination.URL, "https://[" + testKey} {
		var initial atomic.Int32
		source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			initial.Add(1)
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusTemporaryRedirect)
		}))
		t.Cleanup(source.Close)
		got, err := New(time.Second).Do(context.Background(), testTarget(source), http.MethodPut, "/api/v1/plugins/example.sample/state", json.RawMessage(`{"enabled":true}`))
		requireError(t, err, "INCOMPATIBLE", http.StatusTemporaryRedirect, true)
		if got != nil || initial.Load() != 1 || final.Load() != 0 || strings.Contains(err.Error(), testKey) {
			t.Fatal("redirect repeated a mutation or disclosed upstream data")
		}
	}
}

func TestCancellationAndTimeoutTrackWhetherMutationCouldRun(t *testing.T) {
	started := make(chan struct{}, 2)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		started <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	t.Cleanup(server.Close)
	target := testTarget(server)
	const path = "/api/v1/rescan"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := New(time.Second).Do(ctx, target, http.MethodPost, path, nil)
	requireError(t, err, "OFFLINE", 0, false)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
	select {
	case <-started:
		t.Fatal("canceled request reached Agent")
	default:
	}

	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := New(5*time.Second).Do(ctx, target, http.MethodPost, path, nil)
		done <- err
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("Agent did not receive request")
	}
	select {
	case err := <-done:
		requireError(t, err, "OFFLINE", 0, true)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request did not promptly return after cancellation")
	}

	_, err = New(500*time.Millisecond).Do(context.Background(), target, http.MethodPost, path, nil)
	requireError(t, err, "OFFLINE", 0, true)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v", err)
	}
}

func TestResponseLimitsAndCredentialRedaction(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		payload func(*http.Request) string
		code    string
		unknown bool
	}{
		{"invalid success JSON", 200, func(*http.Request) string { return "<html>" }, "INCOMPATIBLE", true},
		{"oversize success", 200, func(*http.Request) string { return `"` + strings.Repeat("x", 9<<20) + `"` }, "INCOMPATIBLE", true},
		{"Agent error is scoped to status", 422, func(r *http.Request) string { return `{"error":"` + testKey + r.Header.Get("apikey") + `"}` }, "REMOTE_ERROR", false},
		{"5xx leaves mutation uncertain", 500, func(*http.Request) string { return `{"error":"failed"}` }, "REMOTE_ERROR", true},
		{"reflected token in success", 200, func(r *http.Request) string { return `"` + r.Header.Get("apikey") + `"` }, "INCOMPATIBLE", true},
		{"escaped reflected key in success", 200, func(*http.Request) string { return `"\u0030` + testKey[1:] + `"` }, "INCOMPATIBLE", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.payload(r))
			}))
			t.Cleanup(server.Close)
			got, err := New(3*time.Second).Do(context.Background(), testTarget(server), http.MethodPost, "/api/v1/rescan", nil)
			requireError(t, err, tc.code, tc.status, tc.unknown)
			if got != nil || strings.Contains(err.Error(), testKey) {
				t.Fatal("upstream response disclosed credential data")
			}
		})
	}
}

func TestOversizedResponseHeadersAreIncompatible(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Agent-Data", strings.Repeat("x", 128<<10))
		io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(server.Close)
	_, err := New(time.Second).Do(context.Background(), testTarget(server), http.MethodPost, "/api/v1/rescan", nil)
	requireError(t, err, "INCOMPATIBLE", 0, true)
}

func TestRejectsInvalidTargetsAndRequestShapes(t *testing.T) {
	for _, endpoint := range []string{
		"http://agent.example",
		"https://user:password@agent.example",
		"https://agent.example#",
		"https://agent.example?",
		"https://agent.example/proxy",
		"https://agent.example:0",
		"https://agent.example:99999",
		"https://agent.example:",
		"https://[invalid.example]",
	} {
		if err := ValidateTarget(Target{Endpoint: endpoint, Secret: testKey}); err == nil {
			t.Errorf("accepted target %s", endpoint)
		}
	}
	for _, endpoint := range []string{testEndpoint, testEndpoint + "/", "https://[::1]:8443"} {
		if err := ValidateTarget(Target{Endpoint: endpoint, Secret: testKey}); err != nil {
			t.Errorf("rejected target %s: %v", endpoint, err)
		}
	}
	for _, key := range []string{testKey + "\n", testKey[:63], strings.Repeat("z", 64)} {
		requireError(t, ValidateTarget(Target{Endpoint: testEndpoint, Secret: key}), "AUTH_FAILED", 0, false)
	}
	requireError(t, ValidateTarget(Target{Endpoint: testEndpoint, Secret: testKey, CAPEM: "invalid"}), "TLS_ERROR", 0, false)

	c := New(time.Second)
	target := Target{Endpoint: testEndpoint, Secret: testKey}
	for _, path := range []string{"", "api/v1/status", "https://other.example", "//other.example", "/%2Fevil", "/api/v1/status#fragment", `/\evil`, "/path with space"} {
		_, err := c.Do(context.Background(), target, http.MethodGet, path, nil)
		requireError(t, err, "INVALID_REQUEST", 0, false)
	}
	_, err := c.Do(context.Background(), target, http.MethodPost, "/api/v1/rescan", json.RawMessage(`{broken`))
	requireError(t, err, "INVALID_REQUEST", 0, false)
	_, err = c.Do(context.Background(), target, http.MethodPost, "/api/v1/rescan", json.RawMessage(`"`+strings.Repeat("x", 2<<20)+`"`))
	requireError(t, err, "INVALID_REQUEST", 0, false)
}

func testTarget(server *httptest.Server) Target {
	return Target{
		Endpoint: server.URL,
		Secret:   testKey,
		CAPEM:    string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})),
	}
}

func requireError(t *testing.T, err error, code string, status int, mayHaveApplied bool) {
	t.Helper()
	var agentErr *Error
	if !errors.As(err, &agentErr) || agentErr.Code != code || agentErr.Status != status || agentErr.MayHaveApplied != mayHaveApplied {
		t.Fatalf("error = %#v; want code %s, HTTP status %d, MayHaveApplied %t", err, code, status, mayHaveApplied)
	}
}

// Verify the Agent's public request authentication format independently of the adapter.
func verifiedNonce(token string, r *http.Request, body []byte) (string, error) {
	parsed, err := jwt.ParseEncrypted(token, []jose.KeyAlgorithm{jose.DIRECT}, []jose.ContentEncryption{jose.A256GCM})
	if err != nil || len(parsed.Headers) != 1 || parsed.Headers[0].KeyID != "local-admin" {
		return "", errors.New("invalid Agent authentication header")
	}
	key, err := hex.DecodeString(testKey)
	if err != nil {
		return "", errors.New("bad test key")
	}
	var claims jwt.Claims
	var binding struct {
		Method string `json:"method"`
		Target string `json:"target"`
		Body   string `json:"sha256"`
	}
	if err := parsed.Claims(key, &claims, &binding); err != nil {
		return "", errors.New("failed to decrypt Agent authentication")
	}
	now := time.Now().Unix()
	if claims.Issuer != "local-admin" || len(claims.Audience) != 1 || claims.Audience[0] != "openice-api" ||
		len(claims.ID) != 32 || claims.Expiry == nil || claims.IssuedAt == nil || int64(*claims.Expiry) <= now ||
		int64(*claims.IssuedAt) > now+3 || int64(*claims.Expiry)-int64(*claims.IssuedAt) != 30 {
		return "", errors.New("invalid Agent authentication claims")
	}
	digest := sha256.Sum256(body)
	if binding.Method != r.Method || binding.Target != r.RequestURI || binding.Body != hex.EncodeToString(digest[:]) {
		return "", errors.New("Agent authentication bound a different request")
	}
	return claims.ID, nil
}
