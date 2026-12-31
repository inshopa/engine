// Package auth holds host-independent account rules. Hosts own persistence,
// transactions, login authority, delivery transports and access to shops.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

type Policy struct {
	SessionTTL       time.Duration
	Password         PasswordPolicy
	OTPAttempts      int
	PasswordAttempts int
	PasswordWindow   time.Duration
}
type Session struct {
	Token, Digest string
	Expires       time.Time
}

func (p Policy) NewSession(now time.Time) Session {
	raw := Random(32)
	return Session{raw, Digest(raw), now.UTC().Add(p.SessionTTL)}
}
func Active(now, expiry time.Time, revoked bool) bool { return !revoked && now.Before(expiry) }
func Random(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}
func Digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func MAC(key, msg string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}
func OTP() (string, error) {
	n, e := rand.Int(rand.Reader, big.NewInt(1000000))
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("%06d", n), nil
}

// Hosts choose the binding (a challenge ID or the canonical phone) and lock
// the challenge or atomically reserve an attempt before comparing.
func VerifyOTP(expected, key, binding, code string) bool {
	return len(code) == 6 && subtle.ConstantTimeCompare([]byte(expected), []byte(MAC(key, binding+code))) == 1
}
func CanAttempt(attempts, limit int) bool { return attempts >= 0 && attempts < limit }
func WithinLimit(count, limit int) bool   { return count > 0 && CanAttempt(count-1, limit) }

func Phone(input string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(input) {
		switch {
		case r >= '\u06f0' && r <= '\u06f9':
			b.WriteRune('0' + r - '\u06f0')
		case r >= '\u0660' && r <= '\u0669':
			b.WriteRune('0' + r - '\u0660')
		case r == ' ' || r == '-' || r == '(' || r == ')':
		default:
			b.WriteRune(r)
		}
	}
	p := b.String()
	switch {
	case strings.HasPrefix(p, "0098"):
		p = p[4:]
	case strings.HasPrefix(p, "+98"):
		p = p[3:]
	case len(p) == 12 && strings.HasPrefix(p, "98"):
		p = p[2:]
	case len(p) == 11 && strings.HasPrefix(p, "0"):
		p = p[1:]
	}
	if len(p) != 10 || p[0] != '9' {
		return ""
	}
	for _, r := range p {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return "+98" + p
}

type Profile struct {
	Subject, Email string
	EmailVerified  bool
}
type IdentityProvider interface {
	Start(ctx context.Context, state, nonce, verifier string) (string, error)
	Verify(ctx context.Context, code, verifier, nonceHash string) (Profile, error)
}
type Authorization struct{ URL, NonceHash, Verifier string }

func Begin(ctx context.Context, p IdentityProvider, state string) (Authorization, error) {
	if state == "" {
		return Authorization{}, errors.New("missing state")
	}
	nonce, verifier := Random(32), Random(32)
	target, err := p.Start(ctx, state, nonce, verifier)
	if err != nil {
		return Authorization{}, err
	}
	return Authorization{target, Digest(nonce), verifier}, nil
}
func Complete(ctx context.Context, p IdentityProvider, code, verifier, nonceHash string) (Profile, error) {
	if code == "" || verifier == "" || nonceHash == "" {
		return Profile{}, errors.New("missing identity proof")
	}
	profile, err := p.Verify(ctx, code, verifier, nonceHash)
	if err != nil {
		return Profile{}, err
	}
	if !ValidSubject(profile.Subject) {
		return Profile{}, errors.New("invalid identity subject")
	}
	return profile, nil
}
func ValidSubject(subject string) bool { return len(subject) > 0 && len(subject) <= 255 }

// A known provider subject cannot be rebound to a different signed-in user.
// The lookup for owner is scoped by issuer and by the host's account namespace.
func CanLink(active, owner string) bool { return active == "" || owner == "" || active == owner }
