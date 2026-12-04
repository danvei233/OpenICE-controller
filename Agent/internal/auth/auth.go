package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"openice/clientauth"
)

type ReplayStore interface {
	// Consume atomically records a key. A duplicate key or storage failure returns an error.
	Consume(key string, expiresAt int64) error
	Prune(expiredThrough int64) error
}

type Auth struct {
	replay ReplayStore
	ID     string
	Key    []byte
}

func New(replay ReplayStore, id string, key []byte) *Auth {
	return &Auth{replay: replay, ID: id, Key: key}
}
func Random() string {
	var b [32]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func (a *Auth) Verify(s string, r *http.Request, body []byte) error {
	bad := errors.New("invalid or replayed apikey")
	if len(s) > 4096 {
		return bad
	}
	t, e := jwt.ParseEncrypted(s, []jose.KeyAlgorithm{jose.DIRECT}, []jose.ContentEncryption{jose.A256GCM})
	if e != nil || len(t.Headers) != 1 || t.Headers[0].KeyID != a.ID {
		return bad
	}
	var c jwt.Claims
	var b clientauth.Binding
	if e = t.Claims(a.Key, &c, &b); e != nil {
		return bad
	}
	now := time.Now()
	if c.Expiry == nil || c.IssuedAt == nil || len(c.ID) != 32 || c.Issuer != a.ID || len(c.Audience) != 1 || c.Audience[0] != "openice-api" || now.Unix() >= int64(*c.Expiry) || int64(*c.IssuedAt) > now.Unix()+3 || int64(*c.Expiry)-int64(*c.IssuedAt) > 60 || int64(*c.Expiry) <= int64(*c.IssuedAt) || b != clientauth.Bind(r, body) {
		return bad
	}
	k := sha256.Sum256([]byte(c.Issuer + ":" + c.ID))
	if a.replay.Consume(hex.EncodeToString(k[:]), int64(*c.Expiry)) != nil {
		return bad
	}
	return nil
}
func (a *Auth) Prune() error { return a.replay.Prune(time.Now().Unix()) }
