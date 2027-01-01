// Package host binds the shared core to a standalone PostgreSQL installation.
package host

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/auth"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/dashboard"
	"inshopa.ir/engine/providers/googleauth"
	"inshopa.ir/engine/providers/smsir"
)

type Config struct {
	PublicURL string
	Shops     map[string]Shop
	Storage   Storage
}

// Zero selects the default product and image counts or no byte quota.
type Limits struct {
	unlimitedProducts bool
	Products          int   `json:"products"`
	Images            int   `json:"imagesPerProduct"`
	Storage           int64 `json:"storageBytes"`
}

// An explicit null disables the product quota. An omitted key retains
// the default. Keep strict decoding even inside this custom decoder.
func (l *Limits) UnmarshalJSON(raw []byte) error {
	defaultProducts := 500
	v := struct {
		Products *int  `json:"products"`
		Images   int   `json:"imagesPerProduct"`
		Storage  int64 `json:"storageBytes"`
	}{Products: &defaultProducts}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return err
	}
	*l = Limits{Images: v.Images, Storage: v.Storage, unlimitedProducts: v.Products == nil}
	if v.Products != nil {
		l.Products = *v.Products
		if l.Products < 1 {
			return errors.New("limits.products must be positive or null")
		}
	}
	return nil
}

type Shop struct {
	Limits           Limits `json:"limits"`
	Events           EventDestination
	BuyerAuth        string
	BuyerEndpoint    string
	BuyerSecret      string
	Key              string
	StorefrontKey    string
	IdentityIssuer   string
	Shipping         orders.ReadShippingRecord
	Cities           map[string][]string
	Gateways         map[string]Gateway
	PreviousGateways map[string][]Gateway
	Google           googleauth.Client
	SMSProvider      smsProvider `json:"smsProvider"`
	SMSKey           string
	SMSTemplate      int
}
type Server struct {
	paymentTransport http.RoundTripper
	DB               *sql.DB
	Config           Config
	storage          *objects
}
type request struct {
	grant      *dashboard.Claims
	buyerGrant *dashboard.Claims
	commercepg.Store
	scope string
	*Server
	*http.Request
	shop   string
	config Shop
	tx     *sql.Tx
}
type object = map[string]any

var invalid = errors.New("invalid request")
var unauthorized = errors.New("unauthorized")
var conflict = errors.New("conflict")
var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,100}$")

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func id() string               { return rand.Text() }
func digest(raw string) string { return auth.Digest(raw) }
func match(a, b string) bool   { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func trusted(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}
func New(db *sql.DB, c Config) (*Server, error) {
	if !trusted(c.PublicURL) || strings.HasSuffix(c.PublicURL, "/") || len(c.Shops) == 0 {
		return nil, invalid
	}
	seen := map[string]bool{}
	for name, shop := range c.Shops {
		if !identifier.MatchString(name) || len(shop.Key) < 32 || seen[shop.Key] {
			return nil, fmt.Errorf("each shop requires a unique key of at least 32 bytes")
		}
		seen[shop.Key] = true
		if shop.Limits.Products < 0 || shop.Limits.Products > 2147483647 || shop.Limits.Images > 2147483647 || shop.Limits.Images < 0 || shop.Limits.Storage < 0 || shop.Limits.Storage > 1<<53-1 {
			return nil, fmt.Errorf("shops.%s.limits: invalid product, image or storage limit", name)
		}
		if shop.Limits.Products == 0 && !shop.Limits.unlimitedProducts {
			shop.Limits.Products = 500
		}
		if shop.Limits.Images == 0 {
			shop.Limits.Images = dashboard.MaxImages
		}
		c.Shops[name] = shop
		if d := shop.Events; d != (EventDestination{}) {
			if !trusted(d.Endpoint) || len(d.Secret) < 32 || seen[d.Secret] {
				return nil, fmt.Errorf("shops.%s.events requires a trusted endpoint and a separate secret of at least 32 bytes", name)
			}
			seen[d.Secret] = true
		}
		if shop.SMSProvider == "" {
			shop.SMSProvider = smsIR
			c.Shops[name] = shop
		}
		if shop.SMSProvider != smsIR {
			return nil, fmt.Errorf("shops.%s.%w", name, errSMSProvider)
		}
		if k := shop.StorefrontKey; k != "" {
			if len(k) < 32 || seen[k] {
				return nil, fmt.Errorf("each storefront key must be distinct and at least 32 bytes")
			}
			seen[k] = true
		}
		for k, g := range shop.Gateways {
			if k == "snapppay" && g.Sandbox {
				for _, prior := range shop.PreviousGateways[k] {
					if prior.Endpoint == "" && !prior.Sandbox && prior.snappBase() == g.snappBase() {
						return nil, fmt.Errorf("gateway settings for %s: stage must differ from production", k)
					}
				}
			}
			if !identifier.MatchString(k) || !g.valid(k) {
				return nil, fmt.Errorf("gateway settings for %s", k)
			}
		}
	}
	s := &Server{DB: db, Config: c}
	if c.Storage.Bucket != "" {
		var err error
		s.storage, err = newObjects(c.Storage)
		if err != nil {
			return nil, err
		}
	}
	if db != nil {
		if err := s.bootstrap(); err != nil {
			return nil, err
		}
	}
	return s, nil
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.management(mux)
	s.storefront(mux)
	mux.HandleFunc("POST /v1/dashboard/{link}/{kind}", s.exchange)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if s.DB.PingContext(r.Context()) != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /v1/{action}", s.handle)
	mux.HandleFunc("GET /return/{shop}/{id}", s.callback)
	mux.HandleFunc("POST /return/{shop}/{id}", s.callback)
	mux.HandleFunc("POST /bale/{shop}/{id}", s.bale)
	return mux
}
func respond(w http.ResponseWriter, v any, e error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if e != nil {
		code := 500
		switch {
		case errors.Is(e, unauthorized):
			code = 401
		case errors.Is(e, invalid):
			code = 400
		case errors.Is(e, sql.ErrNoRows):
			code = 404
		case errors.Is(e, conflict):
			code = 409
		default:
			log.Printf("engine request failed (%T)", e)
		}
		w.WriteHeader(code)
		v = object{"error": http.StatusText(code)}
	}
	json.NewEncoder(w).Encode(v)
}
func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	shop := r.Header.Get("X-Shop-ID")
	if shop == "" {
		var count int
		if err := s.DB.QueryRowContext(r.Context(), "SELECT count(*), coalesce(min(id),'') FROM engine.shops").Scan(&count, &shop); err != nil || count != 1 {
			respond(w, nil, invalid)
			return
		}
	}
	cfg, ok := s.Config.Shops[shop]
	if !ok || !match("Bearer "+cfg.Key, r.Header.Get("Authorization")) {
		respond(w, nil, unauthorized)
		return
	}
	q := &request{Server: s, Request: r, config: cfg, shop: shop}
	v, e := q.route(r.PathValue("action"))
	respond(w, v, e)
}
func (r *request) read(v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		return invalid
	}
	return nil
}
func (r *request) atomic(fn func() error) error {
	tx, e := r.DB.BeginTx(r.Context(), nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	r.tx = tx
	r.Store = commercepg.New(tx)
	defer func() { r.tx = nil; r.Store = commercepg.Store{} }()
	if g := r.buyerGrant; g != nil {
		var ok bool
		if tx.QueryRowContext(r.Context(), "SELECT true FROM dashboard_links WHERE id=$1 AND storefront AND state='active' AND revision=$2 FOR SHARE", g.ID, g.Revision).Scan(&ok) != nil || time.Now().Unix() >= g.Expires {
			return unauthorized
		}
	}
	if g := r.grant; g != nil {
		var ok bool
		if tx.QueryRowContext(r.Context(), "SELECT true FROM dashboard_links WHERE id=$1 AND state='active' AND revision=$2 FOR SHARE", g.ID, g.Revision).Scan(&ok) != nil || time.Now().Unix() >= g.Expires {
			return unauthorized
		}
		if e = r.Audit(r.Context(), "dashboard."+g.Operation, g.ID, object{"request": g.Nonce}); e != nil {
			return e
		}
	}
	if e = fn(); e != nil {
		return e
	}
	return tx.Commit()
}
func (r *request) exec(query string, args ...any) error {
	result, e := r.tx.ExecContext(r.Context(), query, args...)
	if e != nil {
		return e
	}
	n, e := result.RowsAffected()
	if e == nil && n == 0 {
		return conflict
	}
	return e
}
func (r *request) route(action string) (any, error) {
	switch action {
	case "dashboard-site":
		var x struct {
			Link  string
			Token string
		}
		if r.read(&x) != nil {
			return nil, invalid
		}
		return r.prove(x.Link, "site", dashboard.Exchange{Token: x.Token}, true)
	case "shop":
		return object{"id": r.shop}, nil
	case "login", "otp", "verify", "google", "google-return", "identity", "logout", "password", "session":
		return r.auth(action)
	case "upload", "media":
		return r.catalog(action)
	case "refund", "refund-confirm", "refund-status", "payment-review", "zibal-recover":
		return r.admin(action)

	}
	return nil, sql.ErrNoRows
}
func (r *request) issue(buyer string) (any, error) {
	s := buyerPolicy.NewSession(time.Now())
	_, e := r.DB.ExecContext(r.Context(), "INSERT INTO engine.sessions (shop,digest,buyer,expires,storefront_link,storefront_host) VALUES ($1,$2,$3,$4,nullif($5,''),nullif($6,''))", r.shop, s.Digest, buyer, s.Expires, r.linkID(), r.buyerHost())
	return object{"session": s.Token, "buyer": buyer, "expires": s.Expires}, e
}

type smsProvider string

const smsIR smsProvider = "smsir"

var errSMSProvider = errors.New(`smsProvider must be "smsir" or omitted`)

// Only an omitted field defaults. Reject explicit null and empty values.
func (p *smsProvider) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil || value == "" {
		return errSMSProvider
	}
	*p = smsProvider(value)
	return nil
}

func (s Shop) sms() (*smsir.Client, error) {
	switch s.SMSProvider {
	case smsIR:
		return smsir.New(s.SMSKey, s.SMSTemplate)
	default:
		return nil, errSMSProvider
	}
}
func (s *Server) Run(ctx context.Context, addr string) error {
	h := &http.Server{Handler: s.Handler(), Addr: addr, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		h.Shutdown(stop)
	}()
	go s.Work(ctx)
	e := h.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}

func ValidShopID(s string) bool { return identifier.MatchString(s) }
