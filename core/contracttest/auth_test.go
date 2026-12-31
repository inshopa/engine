package contracttest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"inshopa.ir/engine/core/auth"
)

type loginProvider struct{ nonce, verifier string }

func (p *loginProvider) Start(_ context.Context, state, nonce, verifier string) (string, error) {
	p.nonce, p.verifier = nonce, verifier
	return "https://login.example/" + state, nil
}
func (p *loginProvider) Verify(_ context.Context, code, verifier, nonceHash string) (auth.Profile, error) {
	if code != "valid" || verifier != p.verifier || nonceHash != auth.Digest(p.nonce) {
		return auth.Profile{}, errors.New("mismatch")
	}
	return auth.Profile{Subject: "person"}, nil
}
func TestAuthCore(t *testing.T) {
	for _, p := range []auth.Policy{
		{SessionTTL: 24 * time.Hour, Password: auth.PasswordPolicy{Format: "bcrypt", MinBytes: 10, MaxBytes: 72}},
		{SessionTTL: 30 * 24 * time.Hour, Password: auth.PasswordPolicy{Format: "argon2id", MinRunes: 12, MaxRunes: 128, MaxBytes: 1024}},
	} {
		now := time.Unix(100, 0)
		first, second := p.NewSession(now), p.NewSession(now)
		if first.Token == second.Token || first.Digest != auth.Digest(first.Token) || first.Expires.Sub(now) != p.SessionTTL || auth.Active(first.Expires, first.Expires, false) || auth.Active(now, first.Expires, true) {
			t.Fatal("session")
		}
		plain := "a password for tests"
		hash, err := p.Password.Hash(plain)
		if err != nil || !p.Password.Verify(hash, plain) || p.Password.Verify(hash, plain+"a") || p.Password.Valid(strings.Repeat("x", 1025)) {
			t.Fatal("password policy")
		}
	}
	phone := auth.Phone("۰۹۱۲۳۴۵۶۷۸۹")
	code, err := auth.OTP()
	if err != nil || phone != "+989123456789" || len(code) != 6 {
		t.Fatal("challenge")
	}
	expected := auth.MAC("test", phone+code)
	if !auth.VerifyOTP(expected, "test", phone, code) || auth.VerifyOTP(expected, "test", phone+"2", code) || auth.CanAttempt(5, 5) || !auth.WithinLimit(5, 5) || auth.WithinLimit(6, 5) {
		t.Fatal("OTP budget or binding")
	}
	p := new(loginProvider)
	flow, err := auth.Begin(t.Context(), p, "state")
	if err != nil || flow.URL != "https://login.example/state" {
		t.Fatal("start")
	}
	if _, err = auth.Complete(t.Context(), p, "valid", flow.Verifier, "different"); err == nil {
		t.Fatal("nonce mismatch")
	}
	if _, err = auth.Complete(t.Context(), p, "valid", flow.Verifier, flow.NonceHash); err != nil {
		t.Fatal(err)
	}
	if auth.CanLink("one", "two") || !auth.CanLink("one", "one") || !auth.CanLink("one", "") {
		t.Fatal("identity ownership")
	}
	for stop := 1; stop <= 4; stop++ {
		count := 0
		next := func() error {
			count++
			if count == stop {
				return errors.New("stop")
			}
			return nil
		}
		err := (auth.Change{Verify: next, Save: next, Revoke: next}).Apply()
		if count != min(3, stop) || (err == nil) != (stop == 4) {
			t.Fatal("recovery order")
		}
	}
}
