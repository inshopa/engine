package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

// The storage format is chosen by the host, never by the client or a hash prefix.
type PasswordPolicy struct {
	Format                                 string
	MinBytes, MaxBytes, MinRunes, MaxRunes int
}

func (p PasswordPolicy) Valid(s string) bool {
	if !utf8.ValidString(s) || s == "" || len(s) < p.MinBytes || len(s) > p.MaxBytes {
		return false
	}
	n := utf8.RuneCountInString(s)
	return n >= p.MinRunes && (p.MaxRunes == 0 || n <= p.MaxRunes)
}
func (p PasswordPolicy) Hash(s string) (string, error) {
	if !p.Valid(s) {
		return "", errors.New("invalid password")
	}
	switch p.Format {
	case "bcrypt":
		data, e := bcrypt.GenerateFromPassword([]byte(s), bcrypt.DefaultCost)
		return string(data), e
	case "argon2id":
		return hashArgon(s)
	}
	return "", errors.New("unsupported password policy")
}
func (p PasswordPolicy) Verify(encoded, s string) bool {
	if len(s) > p.MaxBytes {
		return false
	}
	switch p.Format {
	case "bcrypt":
		return len(s) <= 72 && bcrypt.CompareHashAndPassword([]byte(encoded), []byte(s)) == nil
	case "argon2id":
		return checkArgon(encoded, s)
	}
	return false
}

// Change runs within the caller's transaction. The host checks and consumes
// its exact proof (or current credential) before mutating any credentials.
type Change struct {
	Verify func() error
	Save   func() error
	Revoke func() error
}

func (c Change) Apply() error {
	if err := c.Verify(); err != nil {
		return err
	}
	if err := c.Save(); err != nil {
		return err
	}
	return c.Revoke()
}

func hashArgon(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32)
	return "$argon2id$v=19$m=65536,t=3,p=2$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key), nil
}
func checkArgon(encoded, password string) bool {
	if len(password) > 1024 {
		return false
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false
	}
	var memory, iterations uint32
	var parallelism uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return false
	}
	// Only this implementation's reviewed parameter set is accepted; corrupted
	// hashes cannot turn a login into attacker-controlled memory allocation.
	if memory != 65536 || iterations != 3 || parallelism != 2 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) != 16 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) != 32 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, 32)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}
