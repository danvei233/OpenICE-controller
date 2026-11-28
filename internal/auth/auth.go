package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"gorm.io/gorm"
	"net/http"
	"openice/clientauth"
	"time"
)

type used struct {
	ID  string `gorm:"primaryKey"`
	Exp int64  `gorm:"index"`
}
type Auth struct {
	db  *gorm.DB
	ID  string
	Key []byte
}

func New(db *gorm.DB, id string, key []byte) (*Auth, error) {
	e := db.AutoMigrate(&used{})
	return &Auth{db, id, key}, e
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
	if a.db.Create(&used{hex.EncodeToString(k[:]), int64(*c.Expiry)}).Error != nil {
		return bad
	}
	return nil
}
func (a *Auth) Prune() { a.db.Where("exp <= ?", time.Now().Unix()).Delete(&used{}) }
