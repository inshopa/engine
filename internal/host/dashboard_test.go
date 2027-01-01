package host

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"inshopa.ir/engine/dashboard"
	"inshopa.ir/engine/internal/database"
	"inshopa.ir/engine/management/contracttest"
)

func TestDashboardDelegation(t *testing.T) {
	dsn := os.Getenv("ENGINE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated test postgres")
	}
	db, e := database.Open(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var name string
	if db.QueryRow("select current_database()").Scan(&name) != nil || name != "inshopa_engine_test" {
		t.Fatal("requires isolated test database")
	}
	if e = database.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	shop, other := uuid(), uuid()
	if _, e = db.Exec("INSERT INTO shops(id,name) VALUES($1,'A'),($2,'B')", shop, other); e != nil {
		t.Fatal(e)
	}
	cfg := Config{PublicURL: "http://localhost:8080", Shops: map[string]Shop{shop: {Key: id() + id(), Cities: map[string][]string{"tehran": {"tehran"}}, Gateways: map[string]Gateway{"saman": {Sandbox: true}}}, other: {Key: id() + id()}}}
	if url := os.Getenv("TEST_S3_ENDPOINT"); url != "" {
		cfg.Storage = Storage{Endpoint: url, Region: "us-east-1", Bucket: os.Getenv("TEST_S3_BUCKET"), AccessKey: os.Getenv("TEST_S3_ACCESS_KEY"), SecretKey: os.Getenv("TEST_S3_SECRET_KEY")}
		if e = InitBucket(t.Context(), cfg.Storage); e != nil {
			t.Fatal(e)
		}
	}
	s, e := New(db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	key := dashboard.Private(dashboard.Random())
	code := dashboard.Random()
	b := dashboard.Binding{ID: uuid(), Platform: uuid(), Base: "https://shop.example/engine", Revision: 1}
	if _, e = db.Exec("INSERT INTO dashboard_links(id,shop,platform,revision,base,issuer_key,state,verifier,expires_at) VALUES($1,$2,$3,1,$4,$5,'pending',$6,now()+interval '10 minutes')", b.ID, shop, b.Platform, b.Base, dashboard.Public(key), dashboard.Hash([]byte(code))); e != nil {
		t.Fatal(e)
	}
	req := &request{Server: s, Request: httptest.NewRequest("POST", "/", nil), shop: shop}
	for _, kind := range []string{"verify", "site", "activate", "status"} {
		c := dashboard.Claims{Kind: kind, Binding: b, Nonce: id()}
		x := dashboard.Exchange{Token: dashboard.Sign(key, c, time.Minute), Code: code}
		p, err := req.prove(b.ID, kind, x, kind == "site")
		if err != nil || p.Check(c, p.Manifest.PublicKey) != nil || p.Manifest.Shop != shop {
			t.Fatal(kind, err)
		}
		if kind == "verify" {
			if _, err = req.prove(b.ID, kind, x, false); err == nil {
				t.Fatal("proof reused")
			}
		}
		b.Shop = shop
	}
	h := s.Handler()
	grant := func(method, path string, raw []byte, actor, idem string) string {
		c := dashboard.Claims{Kind: "request", Binding: b, Actor: actor, Target: path, Operation: dashboard.Operation(method, path), Method: method, Idempotency: idem, Body: dashboard.Hash(raw), Fresh: true}
		return "Dashboard " + dashboard.Sign(key, c, 30*time.Second)
	}
	root := "/v1/shops/" + shop
	invoke := func(shopID, target, auth string) int {
		r := httptest.NewRequest("GET", "/v1/shops/"+shopID+target, nil)
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	tok := grant("GET", "/overview", nil, "actor", "")
	if invoke(other, "/overview", tok) != 401 || invoke(shop, "/products", tok) != 401 {
		t.Fatal("misdirected token")
	}
	if n := invoke(shop, "/overview", tok); n != 200 {
		t.Fatalf("overview %d", n)
	}
	if invoke(shop, "/overview", tok) != 401 {
		t.Fatal("replay")
	}
	if n := invoke(shop, "/dashboard-usage", grant("GET", "/dashboard-usage", nil, "actor", "")); n != 200 {
		t.Fatal(n)
	}
	for _, v := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/gateway-versions", `{"provider":"saman","test_mode":true}`, 201},
		{"PATCH", "/payment-methods/saman", `{"enabled":true}`, 200},
	} {
		r := httptest.NewRequest(v.method, root+v.path, strings.NewReader(v.body))
		r.Header.Set("Authorization", grant(v.method, v.path, []byte(v.body), "actor", ""))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != v.status {
			t.Fatal(v.path, w.Code, w.Body.String())
		}
	}
	proxy := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Session-Token") != "" {
			if strings.HasPrefix(r.URL.Path, "/v1/media/") {
				r.URL.Path = root + strings.TrimPrefix(r.URL.Path, "/v1")
			}
			raw, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(raw))
			suffix := strings.TrimPrefix(r.URL.RequestURI(), root)
			r.Header.Set("Authorization", grant(r.Method, suffix, raw, "actor", r.Header.Get("Idempotency-Key")))
		}
		h.ServeHTTP(w, r)
	})
	contracttest.Seller(t, proxy, shop, map[string]string{"X-Session-Token": "test"}, contracttest.Preconfigured, s.storage != nil, s.DB)
	tok = grant("GET", "/orders", nil, "actor", "")
	if e = DashboardCLI(t.Context(), db, []string{"revoke", "--shop", shop}); e != nil {
		t.Fatal(e)
	}
	if invoke(shop, "/orders", tok) != 401 {
		t.Fatal("revoked")
	}
}
