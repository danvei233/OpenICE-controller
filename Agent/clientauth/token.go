// Package clientauth creates one request-bound JWE for each API operation.
package clientauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"net/http"
	"time"
)

type Binding struct {
	Method string `json:"method"`
	Target string `json:"target"`
	Body   string `json:"sha256"`
}

func Bind(r *http.Request, body []byte) Binding {
	h := sha256.Sum256(body)
	return Binding{r.Method, r.URL.RequestURI(), hex.EncodeToString(h[:])}
}

// Token accepts the 32-byte secret assigned to this caller; keys are admin credentials.
func Token(id string, key []byte, r *http.Request, body []byte) (string, error) {
	enc, e := jose.NewEncrypter(jose.A256GCM, jose.Recipient{Algorithm: jose.DIRECT, Key: key}, (&jose.EncrypterOptions{}).WithType("JWT").WithHeader("kid", id))
	if e != nil {
		return "", e
	}
	var nonce [16]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		return "", e
	}
	now := time.Now()
	return jwt.Encrypted(enc).Claims(jwt.Claims{Issuer: id, Audience: jwt.Audience{"openice-api"}, IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(30 * time.Second)), ID: fmt.Sprintf("%x", nonce)}).Claims(Bind(r, body)).Serialize()
}
