package storage_test

import (
	"bytes"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"openice/clientauth"
	"openice/internal/auth"
	"openice/internal/storage"
)

func openReplayDB(t *testing.T, path string) (*gorm.DB, *sql.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { pool.Close() })
	return db, pool
}

func TestConcurrentVerificationAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite")
	db, pool := openReplayDB(t, path)
	replay, err := storage.NewReplayStore(db)
	if err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{8}, 32)
	a := auth.New(replay, "alice", key)
	req := httptest.NewRequest("GET", "/api/v1/status", nil)
	token, err := clientauth.Token("alice", key, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if a.Verify(token, req, nil) == nil {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("accepted %d concurrent requests", accepted.Load())
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	fresh, err := clientauth.Token("alice", key, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Verify(fresh, req, nil) == nil {
		t.Fatal("accepted fresh token with closed database")
	}
	db2, _ := openReplayDB(t, path)
	reopened, err := storage.NewReplayStore(db2)
	if err != nil {
		t.Fatal(err)
	}
	a = auth.New(reopened, "alice", key)
	if a.Verify(token, req, nil) == nil {
		t.Fatal("accepted spent token after reopening database")
	}
	if err := a.Verify(fresh, req, nil); err != nil {
		t.Fatalf("reopened database rejected unused token: %v", err)
	}
}

func TestLegacyReplayRecordsAndPruning(t *testing.T) {
	db, pool := openReplayDB(t, filepath.Join(t.TempDir(), "core.sqlite"))
	now := time.Now()
	expiry := now.Add(time.Minute)
	// Legacy SHA-256 digest of alice:0123456789abcdef0123456789abcdef.
	const digest = "33d9df2a9290319065938672d2ab1120a318a98b5c773560af039d0ac3b49850"
	for _, ddl := range []string{
		"CREATE TABLE useds (id text, exp integer, PRIMARY KEY (id))",
		"CREATE INDEX idx_useds_exp ON useds(exp)",
	} {
		if _, err := pool.Exec(ddl); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec("INSERT INTO useds(id, exp) VALUES (?, ?), ('expired', ?)", digest, expiry.Unix(), now.Unix()); err != nil {
		t.Fatal(err)
	}
	replay, err := storage.NewReplayStore(db)
	if err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{8}, 32)
	req := httptest.NewRequest("GET", "/api/v1/status", nil)
	enc, err := jose.NewEncrypter(jose.A256GCM, jose.Recipient{Algorithm: jose.DIRECT, Key: key}, (&jose.EncrypterOptions{}).WithHeader("kid", "alice"))
	if err != nil {
		t.Fatal(err)
	}
	token, err := jwt.Encrypted(enc).Claims(jwt.Claims{Issuer: "alice", Audience: jwt.Audience{"openice-api"}, ID: "0123456789abcdef0123456789abcdef", IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(expiry)}).Claims(clientauth.Bind(req, nil)).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	a := auth.New(replay, "alice", key)
	if err := a.Prune(); err != nil {
		t.Fatal(err)
	}
	if a.Verify(token, req, nil) == nil {
		t.Fatal("accepted token already spent by the previous version")
	}
	var retained string
	if err := pool.QueryRow("SELECT group_concat(id) FROM useds").Scan(&retained); err != nil || retained != digest {
		t.Fatalf("records retained after prune = %q, err = %v", retained, err)
	}
}
