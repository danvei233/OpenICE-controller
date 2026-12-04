// Package localauth verifies the Controller's built-in administrator.
package localauth

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"

	"golang.org/x/crypto/argon2"
)

const DefaultPassword = "change-me"

type Administrator struct {
	salt [16]byte
	hash []byte
}

func New(password string) (*Administrator, error) {
	if len(password) < 8 || len(password) > 256 {
		return nil, errors.New("Controller password must be 8 to 256 bytes")
	}
	var admin Administrator
	if _, err := rand.Read(admin.salt[:]); err != nil {
		return nil, err
	}
	admin.hash = passwordHash(password, admin.salt[:])
	return &admin, nil
}

func (a *Administrator) Verify(username, password string) bool {
	if len(password) == 0 || len(password) > 256 {
		return false
	}
	candidate := passwordHash(password, a.salt[:])
	defer clear(candidate)
	return subtle.ConstantTimeCompare(candidate, a.hash)&subtle.ConstantTimeCompare([]byte(username), []byte("admin")) == 1
}

func passwordHash(password string, salt []byte) []byte {
	input := []byte(password)
	defer clear(input)
	return argon2.IDKey(input, salt, 2, 19*1024, 1, 32)
}
