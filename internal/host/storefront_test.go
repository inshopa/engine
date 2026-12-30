package host

import (
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/internal/database"
	"inshopa.ir/engine/storefront/contracttest"
)

func TestSharedStorefront(t *testing.T) {
	dsn := os.Getenv("ENGINE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated inshopa_engine_test")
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
	shop, other := "store-"+id(), "other-"+id()
	var sid string
	if e = db.QueryRow("INSERT INTO shops(id,name) VALUES($1,'A') RETURNING commerce_id", shop).Scan(&sid); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("INSERT INTO shops(id,name) VALUES($1,'B')", other); e != nil {
		t.Fatal(e)
	}
	a := Shop{Key: id() + id(), StorefrontKey: id() + id(), Shipping: orders.ReadShippingRecord{OriginProvince: "a", OriginCity: "b", LocalFeeIrr: 100}, Cities: map[string][]string{"a": {"b"}}, Gateways: map[string]Gateway{"saman": {Sandbox: true}}}
	b := Shop{Key: id() + id(), StorefrontKey: id() + id()}
	server, e := New(db, Config{PublicURL: "http://localhost:8080", Shops: map[string]Shop{shop: a, other: b}})
	if e != nil {
		t.Fatal(e)
	}
	h := server.Handler()
	var tokens []string
	for i, phone := range []string{"+989121234561", "+989121234562"} {
		buyer, token, product := id(), id()+id(), uuid()
		if _, e = db.Exec("INSERT INTO buyers(shop,id,phone,verified) VALUES($1,$2,$3,true)", shop, buyer, phone); e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec("INSERT INTO sessions VALUES($1,$2,$3,$4)", shop, digest(token), buyer, time.Now().Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
		tokens = append(tokens, token)
		if _, e = db.Exec("INSERT INTO products(id,shop_id,title,status) VALUES($1,$2,$3,'published')", product, sid, []string{"Book", "Bag"}[i]); e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec("INSERT INTO product_variants(id,shop_id,product_id,combination_key,price_irr,stock_available) VALUES($1,$2,$3,'default',100000,5)", uuid(), sid, product); e != nil {
			t.Fatal(e)
		}
	}
	for _, tc := range []struct {
		path, shop, key, token string
		status                 int
	}{
		{"/storefront", shop, a.Key, "", 401}, {"/storefront", shop, b.StorefrontKey, "", 401},
		{"/storefront/session", other, b.StorefrontKey, tokens[0], 401},
		{"/storefront/session", shop, a.StorefrontKey, tokens[0], 200},
		{"/shops/" + shop + "/products", shop, a.StorefrontKey, "", 401},
		{"/me/carts/" + uuid(), shop, a.StorefrontKey, tokens[0], 404},
	} {
		req := httptest.NewRequest("GET", "/v1"+tc.path, nil)
		req.Header.Set("X-Shop-ID", tc.shop)
		req.Header.Set("Authorization", "Bearer "+tc.key)
		req.Header.Set("X-Session-Token", tc.token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s: %d", tc.path, rec.Code)
		}
	}
	contracttest.Buyer(t, contracttest.Fixture{Handler: h, Headers: map[string]string{"Authorization": "Bearer " + a.StorefrontKey, "X-Shop-ID": shop}, Shop: sid, Buyer: tokens[0], Other: tokens[1], Province: "a", City: "b"})
}
