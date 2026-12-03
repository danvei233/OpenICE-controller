package auth

import (
	"bytes"
	"errors"
	"net/http"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"openice/clientauth"
)

type testReplayStore map[string]struct{}

func (s testReplayStore) Consume(key string, _ int64) error {
	if _, ok := s[key]; ok {
		return errors.New("already used")
	}
	s[key] = struct{}{}
	return nil
}
func (testReplayStore) Prune(int64) error { return nil }

func TestRequestBindingAndExpiry(t *testing.T) {
	key := bytes.Repeat([]byte{8}, 32)
	a := New(testReplayStore{}, "alice", key)
	r, _ := http.NewRequest("POST", "http://example/p/test?a=1", nil)
	body := []byte("A")
	token, e := clientauth.Token("alice", key, r, body)
	if e != nil {
		t.Fatal(e)
	}
	for _, other := range []struct{ method, target, body string }{{"GET", "/p/test?a=1", "A"}, {"POST", "/p/test?a=2", "A"}, {"POST", "/p/test?a=1", "B"}} {
		q, _ := http.NewRequest(other.method, other.target, nil)
		if a.Verify(token, q, []byte(other.body)) == nil {
			t.Fatal("accepted changed request")
		}
	}
	if err := a.Verify(token, r, body); err != nil {
		t.Fatalf("rejected matching request: %v", err)
	}
	enc, e := jose.NewEncrypter(jose.A256GCM, jose.Recipient{Algorithm: jose.DIRECT, Key: key}, (&jose.EncrypterOptions{}).WithHeader("kid", "alice"))
	if e != nil {
		t.Fatal(e)
	}
	old := time.Now().Add(-time.Minute)
	expired, e := jwt.Encrypted(enc).Claims(jwt.Claims{Issuer: "alice", Audience: jwt.Audience{"openice-api"}, ID: Random()[:32], IssuedAt: jwt.NewNumericDate(old), Expiry: jwt.NewNumericDate(old.Add(time.Second))}).Claims(clientauth.Bind(r, body)).Serialize()
	if e != nil {
		t.Fatal(e)
	}
	if a.Verify(expired, r, body) == nil {
		t.Fatal("accepted expired token")
	}
}
