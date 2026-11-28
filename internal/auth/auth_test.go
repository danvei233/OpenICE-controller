package auth

import (
	"bytes"
	"github.com/glebarez/sqlite"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"openice/clientauth"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSingleUseAndRequestBinding(t *testing.T) {
	key := bytes.Repeat([]byte{8}, 32)
	db, e := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "core.sqlite")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	sql.SetMaxOpenConns(1)
	defer sql.Close()
	a, e := New(db, "alice", key)
	if e != nil {
		t.Fatal(e)
	}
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
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if a.Verify(token, r, body) == nil {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("accepted %d times", accepted.Load())
	}
	a2, _ := New(db, "alice", key)
	if a2.Verify(token, r, body) == nil {
		t.Fatal("accepted after restart")
	}
	enc, _ := jose.NewEncrypter(jose.A256GCM, jose.Recipient{Algorithm: jose.DIRECT, Key: key}, (&jose.EncrypterOptions{}).WithHeader("kid", "alice"))
	old := time.Now().Add(-time.Minute)
	expired, _ := jwt.Encrypted(enc).Claims(jwt.Claims{Issuer: "alice", Audience: jwt.Audience{"openice-api"}, ID: Random()[:32], IssuedAt: jwt.NewNumericDate(old), Expiry: jwt.NewNumericDate(old.Add(time.Second))}).Claims(clientauth.Bind(r, body)).Serialize()
	if a.Verify(expired, r, body) == nil {
		t.Fatal("accepted expired token")
	}
}
