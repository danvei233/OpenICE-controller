// Package agenthttp connects the Controller to an Agent's authenticated HTTPS API.
package agenthttp

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"openice/clientauth"
)

const (
	defaultTimeout = 10 * time.Second
	maxTimeout     = 30 * time.Second
	maxRequest     = 2 << 20 // Matches the Agent HTTP request limit.
	maxResponse    = 8 << 20
	maxRequestURI  = 16 << 10
	maxEndpoint    = 2 << 10
	maxCAPEM       = 1 << 20
)

// Target specifies an HTTPS origin and the Agent's 64-hex local-admin key.
// CAPEM selects the private trust roots for this Agent; an empty value uses system trust.
type Target struct {
	Endpoint string
	Secret   string
	CAPEM    string
}

// Error reports a failure without exposing upstream content or credentials.
type Error struct {
	Code    string
	Message string
	Status  int // Zero if there was no usable HTTP response.

	// MayHaveApplied reports that a mutation reached, or might have reached,
	// the Agent without a definitive result.
	MayHaveApplied bool

	cause error // Only standard context errors are exposed through Unwrap.
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.cause }

type Client struct {
	timeout time.Duration
}

func New(timeout time.Duration) *Client {
	return &Client{timeout: boundedTimeout(timeout)}
}

func boundedTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return defaultTimeout
	}
	return min(timeout, maxTimeout)
}

func ValidateTarget(target Target) error {
	_, err := parseTarget(target)
	return err
}

type verifiedTarget struct {
	origin *url.URL
	key    [32]byte
	roots  *x509.CertPool
}

func parseTarget(target Target) (verifiedTarget, error) {
	invalidEndpoint := &Error{Code: "INVALID_TARGET", Message: "Agent endpoint must be an HTTPS origin with a valid host and port"}
	if len(target.Endpoint) > maxEndpoint || strings.ContainsAny(target.Endpoint, "?#") {
		return verifiedTarget{}, invalidEndpoint
	}
	origin, err := url.Parse(target.Endpoint)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		(origin.Path != "" && origin.Path != "/") || origin.RawPath != "" || origin.Opaque != "" ||
		!validHost(origin) {
		return verifiedTarget{}, invalidEndpoint
	}
	var parsed verifiedTarget
	invalidKey := &Error{Code: "AUTH_FAILED", Message: "Agent local-admin key must contain exactly 64 hexadecimal characters"}
	if len(target.Secret) != hex.EncodedLen(len(parsed.key)) {
		return verifiedTarget{}, invalidKey
	}
	if _, err := hex.Decode(parsed.key[:], []byte(target.Secret)); err != nil {
		return verifiedTarget{}, invalidKey
	}
	roots, err := certPool(target.CAPEM)
	if err != nil {
		return verifiedTarget{}, err
	}
	parsed.origin, parsed.roots = origin, roots
	return parsed, nil
}

func validHost(origin *url.URL) bool {
	if strings.HasSuffix(origin.Host, ":") {
		return false
	}
	if port := origin.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return false
		}
	}
	hostname := origin.Hostname()
	if strings.HasPrefix(origin.Host, "[") {
		addr, err := netip.ParseAddr(hostname)
		return err == nil && addr.Is6()
	}
	return !strings.ContainsAny(hostname, ":[]")
}

func certPool(caPEM string) (*x509.CertPool, error) {
	if caPEM == "" {
		return nil, nil
	}
	invalidCA := &Error{Code: "TLS_ERROR", Message: "Agent CA must contain valid PEM certificates"}
	if len(caPEM) > maxCAPEM {
		return nil, invalidCA
	}
	pool := x509.NewCertPool()
	remaining := bytes.TrimSpace([]byte(caPEM))
	if len(remaining) == 0 {
		return nil, invalidCA
	}
	for len(remaining) != 0 {
		if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return nil, invalidCA
		}
		// Decode one block at a time: pem.Decode otherwise skips malformed blocks.
		current := remaining
		remaining = nil
		if next := bytes.Index(current[1:], []byte("-----BEGIN ")); next >= 0 {
			current, remaining = current[:next+1], current[next+1:]
		}
		block, rest := pem.Decode(current)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
			return nil, invalidCA
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, invalidCA
		}
		pool.AddCert(cert)
	}
	return pool, nil
}

// Do sends a single request for an operation selected by the application.
// path is an absolute local request URI, with its optional query already encoded.
func (c *Client) Do(ctx context.Context, target Target, method, path string, body json.RawMessage) (json.RawMessage, error) {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return nil, &Error{Code: "INVALID_REQUEST", Message: "Unsupported Agent request method"}
	}
	requestURI, err := localRequestURI(path)
	if err != nil {
		return nil, err
	}
	if len(body) > maxRequest || (len(body) != 0 && !json.Valid(body)) {
		return nil, &Error{Code: "INVALID_REQUEST", Message: "Agent request body must be valid JSON no larger than 2 MiB"}
	}
	parsed, err := parseTarget(target)
	if err != nil {
		return nil, err
	}
	defer clear(parsed.key[:])

	timeout := boundedTimeout(c.timeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, transportError(err, ctx, 0, false)
	}
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	requestURI.Scheme, requestURI.Host = parsed.origin.Scheme, parsed.origin.Host
	req, err := http.NewRequestWithContext(ctx, method, requestURI.String(), bytes.NewReader(body))
	if err != nil || req.URL.RequestURI() != path {
		return nil, &Error{Code: "INVALID_REQUEST", Message: "Invalid Agent request path"}
	}
	if len(body) != 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	token, err := clientauth.Token("local-admin", parsed.key[:], req, body)
	if err != nil {
		return nil, &Error{Code: "AUTH_FAILED", Message: "Could not generate Agent authentication"}
	}
	req.Header.Set("apikey", token)

	dialer := &net.Dialer{Timeout: timeout}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	transport := &http.Transport{
		DialContext:            dialer.DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: parsed.roots},
		TLSHandshakeTimeout:    timeout,
		MaxResponseHeaderBytes: 64 << 10,
		DisableKeepAlives:      true,
		DisableCompression:     true,
		Protocols:              protocols,
	}
	// One fresh HTTP/1.x connection prevents request retries on reused connections.
	// RoundTrip neither follows Location nor consults a cookie jar.
	res, err := transport.RoundTrip(req)
	write := method != http.MethodGet
	if err != nil {
		return nil, transportError(err, ctx, 0, write && connected.Load())
	}
	defer res.Body.Close()
	status := res.StatusCode
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return nil, &Error{Code: "AUTH_FAILED", Message: "Agent rejected authentication", Status: status}
	case status >= 300 && status < 400:
		return nil, &Error{Code: "INCOMPATIBLE", Message: "Agent returned a redirect", Status: status, MayHaveApplied: write}
	case status < 200 || status >= 300:
		return nil, &Error{Code: "REMOTE_ERROR", Message: "Agent rejected the operation", Status: status, MayHaveApplied: write && status >= 500}
	case status == http.StatusNoContent:
		return json.RawMessage("null"), nil
	}
	upstream, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return nil, transportError(err, ctx, status, write)
	}
	if len(upstream) > maxResponse || !json.Valid(upstream) || reflectsCredential(upstream, token, target.Secret) {
		return nil, &Error{Code: "INCOMPATIBLE", Message: "Agent returned an invalid JSON response", Status: status, MayHaveApplied: write}
	}
	return json.RawMessage(upstream), nil
}

func localRequestURI(path string) (*url.URL, error) {
	invalidPath := &Error{Code: "INVALID_REQUEST", Message: "Invalid Agent request path"}
	if len(path) > maxRequestURI || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "# \t\r\n") {
		return nil, invalidPath
	}
	u, err := url.ParseRequestURI(path)
	if err != nil || u.IsAbs() || u.Host != "" || u.User != nil || u.Opaque != "" ||
		strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, `\`) {
		return nil, invalidPath
	}
	return u, nil
}

func transportError(err error, ctx context.Context, status int, mayHaveApplied bool) *Error {
	if cause := ctx.Err(); cause != nil {
		message := "Agent request was canceled"
		if cause == context.DeadlineExceeded {
			message = "Agent request timed out"
		}
		return &Error{Code: "OFFLINE", Message: message, Status: status, MayHaveApplied: mayHaveApplied, cause: cause}
	}
	var certError *tls.CertificateVerificationError
	var recordError tls.RecordHeaderError
	var alert tls.AlertError
	var opError *net.OpError
	if errors.As(err, &certError) || errors.As(err, &recordError) || errors.As(err, &alert) ||
		errors.Is(err, http.ErrSchemeMismatch) || strings.HasPrefix(err.Error(), "tls:") ||
		(errors.As(err, &opError) && strings.HasPrefix(opError.Err.Error(), "tls:")) {
		return &Error{Code: "TLS_ERROR", Message: "Agent TLS connection could not be verified", Status: status, MayHaveApplied: mayHaveApplied}
	}
	var httpError *http.ProtocolError
	var headerError textproto.ProtocolError
	// net/http does not export a typed error for an over-limit or malformed response status line.
	detail := strings.TrimPrefix(err.Error(), "net/http: HTTP/1.x transport connection broken: ")
	if errors.As(err, &httpError) || errors.As(err, &headerError) ||
		strings.HasPrefix(detail, "net/http: server response headers exceeded ") ||
		strings.HasPrefix(detail, "malformed HTTP ") {
		return &Error{Code: "INCOMPATIBLE", Message: "Agent returned an invalid HTTP response", Status: status, MayHaveApplied: mayHaveApplied}
	}
	return &Error{Code: "OFFLINE", Message: "Agent connection failed", Status: status, MayHaveApplied: mayHaveApplied}
}

func reflectsCredential(body []byte, token, secret string) bool {
	secret = strings.ToLower(secret)
	contains := func(text string) bool {
		return strings.Contains(text, token) || strings.Contains(strings.ToLower(text), secret)
	}
	if contains(string(body)) {
		return true
	}
	if bytes.Contains(body, []byte(`\u`)) {
		// Check decoded JSON strings too, in case the upstream escaped the credential.
		d := json.NewDecoder(bytes.NewReader(body))
		d.UseNumber()
		for {
			value, err := d.Token()
			if err != nil {
				break
			}
			if text, ok := value.(string); ok && contains(text) {
				return true
			}
		}
	}
	return false
}
