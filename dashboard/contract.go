// Package dashboard defines the optional server-to-server dashboard protocol.
package dashboard

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"inshopa.ir/engine/management"
)

const Protocol = "inshopa-dashboard-v1"
const MaxImages = 10
const MaxImageBytes = 10_000_000

var ManagementVersion string

var enc = base64.RawURLEncoding

func Encode(p []byte) string { return enc.EncodeToString(p) }
func Random() string         { p := make([]byte, 32); rand.Read(p); return Encode(p) }
func Hash(p []byte) string   { h := sha256.Sum256(p); return Encode(h[:]) }
func Private(seed string) ed25519.PrivateKey {
	b, e := enc.DecodeString(seed)
	if e != nil || len(b) != ed25519.SeedSize {
		return nil
	}
	return ed25519.NewKeyFromSeed(b)
}
func Public(key ed25519.PrivateKey) string { return Encode(key.Public().(ed25519.PublicKey)) }

type Binding struct {
	ID       string `json:"id"`
	Base     string `json:"base"`
	Platform string `json:"platform"`
	Shop     string `json:"shop,omitempty"`
	Revision int64  `json:"revision"`
}
type Claims struct {
	BuyerProvider string `json:"buyerProvider,omitempty"`
	Builtin       bool   `json:"builtin,omitempty"`
	Host          string `json:"host,omitempty"`
	PaymentHost   string `json:"paymentHost,omitempty"`
	CommerceID    string `json:"commerceId,omitempty"`
	Instance      string `json:"instance,omitempty"`
	Session       string `json:"session,omitempty"`
	Phone         string `json:"phone,omitempty"`
	BuyerAuth     string `json:"buyerAuth,omitempty"`
	Binding
	Kind        string `json:"kind"`
	Nonce       string `json:"nonce"`
	Expires     int64  `json:"expires"`
	Actor       string `json:"actor,omitempty"`
	Method      string `json:"method,omitempty"`
	Target      string `json:"target,omitempty"`
	Body        string `json:"body,omitempty"`
	Operation   string `json:"operation,omitempty"`
	Delivery    bool   `json:"delivery,omitempty"`
	Fresh       bool   `json:"fresh,omitempty"`
	Idempotency string `json:"idempotency,omitempty"`
}
type Readiness struct {
	Products bool     `json:"products"`
	Shipping bool     `json:"shipping"`
	Methods  []string `json:"methods"`
}

func (v Readiness) Ready() bool { return v.Products && v.Shipping && len(v.Methods) > 0 }

type Runtime struct {
	Version       string `json:"version"`
	Compatibility string `json:"compatibility"`
}

type Manifest struct {
	Runtime        *Runtime   `json:"runtime,omitempty"`
	BuyerProvider  string     `json:"buyerProvider,omitempty"`
	GoogleCallback string     `json:"googleCallback,omitempty"`
	Ready          *Readiness `json:"ready,omitempty"`
	BuyerVersion   string     `json:"buyerVersion,omitempty"`
	BuyerAuth      string     `json:"buyerAuth,omitempty"`
	BuyerMedia     bool       `json:"buyerMedia,omitempty"`
	BuyerReturns   bool       `json:"buyerReturns,omitempty"`
	Binding
	Version       string   `json:"version"`
	Management    string   `json:"managementVersion"`
	MaxImages     int      `json:"maxImages"`
	MaxImageBytes int      `json:"maxImageBytes"`
	Instance      string   `json:"instance"`
	Name          string   `json:"name"`
	PublicKey     string   `json:"publicKey"`
	Operations    []string `json:"operations"`
	Images        bool     `json:"images"`
	Gateways      []string `json:"gateways"`
	Sandbox       []string `json:"sandbox"`
	CommerceID    string   `json:"commerceId"`
}
type Exchange struct {
	Token string `json:"token"`
	Code  string `json:"code,omitempty"`
}
type Proof struct {
	Manifest  Manifest `json:"manifest"`
	Signature string   `json:"signature"`
}

func Sign(key ed25519.PrivateKey, c Claims, ttl time.Duration) string {
	c.Expires = time.Now().Add(ttl).Unix()
	if c.Nonce == "" {
		c.Nonce = Random()
	}
	raw, _ := json.Marshal(c)
	return Encode(raw) + "." + Encode(ed25519.Sign(key, append([]byte(Protocol+"."), raw...)))
}

var ErrInvalid = errors.New("invalid dashboard proof")

func Verify(pub, token, kind string) (Claims, error) {
	var c Claims
	a, b, _ := strings.Cut(token, ".")
	raw, e := enc.DecodeString(a)
	sig, err := enc.DecodeString(b)
	key, kerr := enc.DecodeString(pub)
	if len(token) > 8192 || e != nil || err != nil || kerr != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, append([]byte(Protocol+"."), raw...), sig) || json.Unmarshal(raw, &c) != nil || c.Kind != kind || c.Nonce == "" || c.Expires <= time.Now().Unix() {
		return Claims{}, ErrInvalid
	}
	return c, nil
}
func Fingerprint(m Manifest) string { b, _ := json.Marshal(m); return Hash(b) }
func (p Proof) Check(ch Claims, key string) error {
	m := p.Manifest
	c, e := Verify(key, p.Signature, "proof")
	b := ch.Binding
	if b.Shop == "" {
		b.Shop = m.Shop
	}
	if e != nil || m.PublicKey != key || m.Version != Protocol || m.Instance == "" || m.Binding != b || !Part.MatchString(m.Shop) || c.Binding != b || c.Nonce != ch.Nonce || c.Body != Fingerprint(m) || c.Operation != ch.Kind {
		return ErrInvalid
	}
	return nil
}

var Part = regexp.MustCompile("^[a-zA-Z0-9_-]{1,100}$")

func ValidBase(base string) bool {
	u, e := url.Parse(base)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Host != strings.ToLower(u.Hostname()) || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || u.String() != base || u.RawPath != "" || strings.ContainsAny(base, "?#%") || len(base) > 512 {
		return false
	}
	for _, part := range strings.Split(u.Path, "/")[1:] {
		if !Part.MatchString(part) {
			return false
		}
	}
	return true
}

type route struct {
	method, op string
	pattern    *regexp.Regexp
}

var routes []route
var Operations []string

func init() {
	var spec struct {
		Info  struct{ Version string }
		Paths map[string]map[string]json.RawMessage
	}
	if e := json.Unmarshal([]byte(management.OpenAPI), &spec); e != nil {
		panic(e)
	}
	ManagementVersion = spec.Info.Version
	add := func(method, path, op string) {
		parts := strings.Split(path, "/")
		for i, s := range parts {
			if strings.HasPrefix(s, "{") {
				parts[i] = "[a-zA-Z0-9_-]{1,100}"
			} else {
				parts[i] = regexp.QuoteMeta(s)
			}
		}
		routes = append(routes, route{method, op, regexp.MustCompile("^" + strings.Join(parts, "/") + "$")})
		Operations = append(Operations, op)
	}
	for path, methods := range spec.Paths {
		for verb, b := range methods {
			if verb == "parameters" {
				continue
			}
			var entry struct{ OperationID string }
			if json.Unmarshal(b, &entry) != nil || entry.OperationID == "" {
				panic(fmt.Errorf("missing operation %s", path))
			}
			add(strings.ToUpper(verb), strings.TrimPrefix(path, "/v1/shops/{shopId}"), entry.OperationID)
		}
	}
	add("GET", "/overview", "overview")
	add("GET", "/dashboard-usage", "usage")
	add("PUT", "/media/uploads/{id}", "upload")
	add("GET", "/media/{id}", "image")
}
func Operation(method, target string) string {
	path, _, _ := strings.Cut(target, "?")
	for _, r := range routes {
		if r.method == method && r.pattern.MatchString(path) {
			return r.op
		}
	}
	return ""
}
