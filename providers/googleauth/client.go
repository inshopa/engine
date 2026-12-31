// Package googleauth implements Google's documented server OIDC flow through maintained clients.
package googleauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"inshopa.ir/engine/core/auth"
)

const Issuer = "https://accounts.google.com"

type Client struct {
	ClientID, ClientSecret, RedirectURI string
	Transport                           http.RoundTripper
}
type Identity = auth.Profile

func (c Client) provider(ctx context.Context) (context.Context, *oidc.Provider, error) {
	client := &http.Client{Transport: c.Transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx = oidc.ClientContext(ctx, client)
	p, err := oidc.NewProvider(ctx, Issuer)
	return ctx, p, err
}
func (c Client) oauth(p *oidc.Provider) oauth2.Config {
	return oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: c.RedirectURI, Endpoint: p.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email"}}
}
func (c Client) Start(ctx context.Context, state, nonce, verifier string) (string, error) {
	_, p, err := c.provider(ctx)
	if err != nil {
		return "", err
	}
	cfg := c.oauth(p)
	return cfg.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "select_account")), nil
}
func (c Client) Verify(ctx context.Context, code, verifier, nonceHash string) (Identity, error) {
	invalid := errors.New("invalid Google identity proof")
	ctx, p, err := c.provider(ctx)
	if err != nil {
		return Identity{}, err
	}
	cfg := c.oauth(p)
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Identity{}, err
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || len(raw) > 32768 {
		return Identity{}, invalid
	}
	id, err := p.Verifier(&oidc.Config{ClientID: c.ClientID, SupportedSigningAlgs: []string{oidc.RS256}}).Verify(ctx, raw)
	if err != nil {
		return Identity{}, invalid
	}
	h := sha256.Sum256([]byte(id.Nonce))
	actual := hex.EncodeToString(h[:])
	if id.Nonce == "" || subtle.ConstantTimeCompare([]byte(actual), []byte(nonceHash)) != 1 || len(id.Subject) < 1 || len(id.Subject) > 255 || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) || id.IssuedAt.Before(time.Now().Add(-10*time.Minute)) {
		return Identity{}, invalid
	}
	var claims struct {
		Email           string `json:"email"`
		EmailVerified   bool   `json:"email_verified"`
		AuthorizedParty string `json:"azp"`
	}
	if id.Claims(&claims) != nil || len(claims.Email) > 320 || (claims.EmailVerified && claims.Email == "") || (claims.AuthorizedParty != "" && claims.AuthorizedParty != c.ClientID) || (len(id.Audience) > 1 && claims.AuthorizedParty != c.ClientID) {
		return Identity{}, invalid
	}
	if id.AccessTokenHash != "" && id.VerifyAccessToken(token.AccessToken) != nil {
		return Identity{}, invalid
	}
	return Identity{Subject: id.Subject, Email: claims.Email, EmailVerified: claims.EmailVerified}, nil
}
