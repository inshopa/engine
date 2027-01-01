package host

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/dashboard"
	"inshopa.ir/engine/internal/database"
	"inshopa.ir/engine/storefront/contracttest"
)

type identityTransport func(*http.Request) (*http.Response, error)

func (f identityTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSharedStorefront(t *testing.T) {
	t.Run("independent", func(t *testing.T) { exerciseStorefront(t, false, false) })
	t.Run("builtin", func(t *testing.T) { exerciseStorefront(t, true, false) })
}
func TestSharedPaymentMethods(t *testing.T) { exerciseStorefront(t, true, true) }
func exerciseStorefront(t *testing.T, builtin, methods bool) {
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
	a := Shop{IdentityIssuer: "https://identity.example", Key: id() + id(), StorefrontKey: id() + id(), Shipping: orders.ReadShippingRecord{OriginProvince: "a", OriginCity: "b", LocalFeeIrr: 100}, Cities: map[string][]string{"a": {"b"}}, Gateways: map[string]Gateway{"saman": {Sandbox: true}}}
	b := Shop{IdentityIssuer: a.IdentityIssuer, Key: id() + id(), StorefrontKey: id() + id()}
	origin := "http://localhost:8080"
	if methods {
		origin = "https://test.example"
		a.Gateways = map[string]Gateway{"snapppay": recoveryGateway(t, "snapppay"), "payping": {Merchant: id()}}
	}
	server, e := New(db, Config{PublicURL: origin, Shops: map[string]Shop{shop: a, other: b}})
	if e != nil {
		t.Fatal(e)
	}
	h := server.Handler()
	t.Run("same managed identity in two shops", func(t *testing.T) {
		login := func(selector, key string) (string, string) {
			t.Helper()
			req := httptest.NewRequest("POST", "/v1/identity", strings.NewReader(`{"identity":{"issuer":"https://identity.example","subject":"same","phone":"+989120001111","verified":true}}`))
			req.Header.Set("X-Shop-ID", selector)
			req.Header.Set("Authorization", "Bearer "+key)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var reply struct{ Buyer, Session string }
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &reply) != nil || reply.Buyer == "" || reply.Session == "" {
				t.Fatal("identity", rec.Code)
			}
			return reply.Buyer, reply.Session
		}
		first, token := login(shop, a.Key)
		second, _ := login(other, b.Key)
		again, _ := login(shop, a.Key)
		if first == second || first != again {
			t.Fatal("subject ownership")
		}
		req := httptest.NewRequest("GET", "/v1/storefront/session", nil)
		req.Header.Set("X-Shop-ID", other)
		req.Header.Set("Authorization", "Bearer "+b.StorefrontKey)
		req.Header.Set("X-Session-Token", token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatal("session crossed shops", rec.Code)
		}
	})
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
	if builtin {
		key := dashboard.Private(dashboard.Random())
		bind := dashboard.Binding{ID: uuid(), Platform: uuid(), Shop: shop, Base: "https://shop.example/engine", Revision: 1}
		var instance string
		if err := db.QueryRow("SELECT id FROM dashboard_instance").Scan(&instance); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO dashboard_links(id,shop,platform,revision,base,issuer_key,state,expires_at,storefront) VALUES($1,$2,$3,1,$4,$5,'verified',now()+interval '10 minutes',true)", bind.ID, shop, bind.Platform, bind.Base, dashboard.Public(key)); err != nil {
			t.Fatal(err)
		}
		host := "shop.example"
		sign := func(req *http.Request) {
			raw, _ := io.ReadAll(req.Body)
			req.Body = io.NopCloser(bytes.NewReader(raw))
			target := strings.TrimPrefix(req.URL.RequestURI(), "/v1")
			c := dashboard.Claims{Binding: bind, Method: req.Method, Target: target, Body: dashboard.Hash(raw), Operation: dashboard.BuyerOperation(req.Method, target), Kind: "storefront", Session: dashboard.Hash([]byte(req.Header.Get("X-Session-Token"))), Host: host, PaymentHost: host, Idempotency: req.Header.Get("Idempotency-Key"), CommerceID: sid, Instance: instance, BuyerAuth: server.Config.Shops[shop].buyerMode(), BuyerProvider: server.Config.Shops[shop].buyerProvider()}
			if c.Operation == "auth/exchange" {
				c.Actor = uuid()
				c.Phone = req.Header.Get("Test-Phone")
			}
			req.Header.Set("X-Shop-ID", shop)
			req.Header.Set("Authorization", "Storefront "+dashboard.Sign(key, c, 30*time.Second))
		}
		test := func(req *http.Request, status int) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != status {
				t.Fatalf("%s: expected %d got %d %s", req.URL, status, rec.Code, rec.Body.String())
			}
			return rec
		}
		req := httptest.NewRequest("GET", "/v1/storefront", nil)
		sign(req)
		test(req, 401)
		for _, kind := range []string{"probe", "activate", "activate"} {
			c := dashboard.Claims{Binding: bind, Kind: kind, Nonce: id(), Host: host}
			actor := &request{Server: server, Request: req}
			proof, err := actor.prove(bind.ID, kind, dashboard.Exchange{Token: dashboard.Sign(key, c, time.Minute)}, false)
			if err != nil || proof.Check(c, proof.Manifest.PublicKey) != nil || !proof.Manifest.SupportsBuyer() {
				t.Fatal(kind, err)
			}
		}
		for i, phone := range []string{"09121234561", "09121234562"} {
			req := httptest.NewRequest("POST", "/v1/storefront/auth/exchange", nil)
			req.Header.Set("Test-Phone", phone)
			sign(req)
			out := test(req, 200)
			var session struct{ Session string }
			if json.Unmarshal(out.Body.Bytes(), &session) != nil || session.Session == "" {
				t.Fatal("missing local session")
			}
			tokens[i] = session.Session
			test(req, 401)
		}
		req = httptest.NewRequest("GET", "/v1/storefront/session", nil)
		req.Header.Set("X-Session-Token", tokens[0])
		sign(req)
		req.Header.Set("X-Session-Token", tokens[1])
		test(req, 401)
		req.Header.Set("X-Session-Token", tokens[0])
		test(req, 200)
		test(req, 401)
		host = "wrong.example"
		sign(req)
		test(req, 401)
		host = "shop.example"
		req = httptest.NewRequest("GET", "/v1/storefront/sitemap", nil)
		sign(req)
		test(req, 200)
		var variant string
		if err := db.QueryRow("SELECT id FROM product_variants WHERE shop_id=$1 LIMIT 1", sid).Scan(&variant); err != nil {
			t.Fatal(err)
		}
		cart := "/v1/me/carts/" + sid
		signed := func(method, path, body string, want int) object {
			req := httptest.NewRequest(method, path, strings.NewReader(body))
			req.Header.Set("X-Session-Token", tokens[0])
			sign(req)
			var result object
			if err := json.Unmarshal(test(req, want).Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			return result
		}
		if methods {
			contracttest.Methods(t, contracttest.MethodFixture{DB: db, Shop: sid, Variant: variant, Province: "a", City: "b", Fee: 100,
				Install: func(rt http.RoundTripper) { server.paymentTransport = rt },
				Enable: func(name string, on bool) {
					if _, err := db.Exec("UPDATE gateway_settings SET enabled=$3 WHERE shop_id=$1 AND provider=$2", sid, name, on); err != nil {
						t.Fatal(err)
					}
				},
				Send: func(method, path, idem string, body object, status int) object {
					raw, _ := json.Marshal(body)
					req := httptest.NewRequest(method, path, bytes.NewReader(raw))
					req.Header.Set("X-Session-Token", tokens[0])
					req.Header.Set("Idempotency-Key", idem)
					sign(req)
					var result object
					if err := json.Unmarshal(test(req, status).Body.Bytes(), &result); err != nil {
						t.Fatal(err)
					}
					return result
				},
			})
			return
		}
		signed("PUT", cart+"/items/"+variant, `{"quantity":1}`, 200)
		contracttest.Readiness(t, db, sid, func(enabled bool) {
			if _, err := db.Exec("UPDATE gateway_settings SET enabled=$2 WHERE shop_id=$1", sid, enabled); err != nil {
				t.Fatal(err)
			}
		}, func(sub *testing.T, want bool, status int) string {
			if signed("GET", "/v1/storefront", "", 200)["purchasing_available"] != want {
				sub.Fatal("public disagrees")
			}
			path := "/dashboard-usage"
			c := dashboard.Claims{Kind: "request", Binding: bind, Actor: "actor", Target: path, Operation: dashboard.Operation("GET", path), Method: "GET", Body: dashboard.Hash(nil), Fresh: true}
			panel := httptest.NewRequest("GET", "/v1/shops/"+shop+path, nil)
			panel.Header.Set("Authorization", "Dashboard "+dashboard.Sign(key, c, 30*time.Second))
			var result struct{ Ready *dashboard.Readiness }
			if err := json.Unmarshal(test(panel, 200).Body.Bytes(), &result); err != nil || result.Ready == nil || result.Ready.Ready() != want {
				sub.Fatal("panel disagrees", err, result.Ready)
			}
			response := signed("POST", cart+"/shipping-quotes", `{"destination":{"full_name":"Test Buyer","province_id":"a","city_id":"b","postal_code":"1234567890","address":"A valid street address"}}`, status)
			if want {
				return ""
			}
			return response["error"].(object)["code"].(string)
		})
		signed("DELETE", cart+"/items/"+variant, "", 200)
		delegated := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sign(r); h.ServeHTTP(w, r) })
		contracttest.Buyer(t, contracttest.Fixture{Handler: delegated, Shop: sid, Buyer: tokens[0], Other: tokens[1], Province: "a", City: "b"})
		var saved, attempt string
		if err := db.QueryRow("SELECT callback_url,id FROM payment_attempts WHERE shop_id=$1", sid).Scan(&saved, &attempt); err != nil || saved != "https://shop.example/payments/engine/"+bind.ID+"/"+attempt {
			t.Fatal("callback", err, saved)
		}
		// Keep the signed host fixed and simulate a domain change on the stored attempt.
		var order string
		if err := db.QueryRow("UPDATE payment_attempts SET status='pending',original_host='https://previous.example' WHERE id=$1 AND original_host='https://shop.example' RETURNING order_id", attempt).Scan(&order); err != nil {
			t.Fatal(err)
		}
		job := "payment-" + attempt
		if _, err := db.Exec(`INSERT INTO jobs(shop,id,kind,payload) VALUES($1,$2,'payment','{}') ON CONFLICT(shop,id) DO UPDATE SET due=now(),tries=0,payload='{}'`, shop, job); err != nil {
			t.Fatal(err)
		}
		for _, previous := range []bool{true, false} {
			if !previous {
				if _, err := db.Exec("UPDATE payment_attempts SET original_host='https://shop.example' WHERE id=$1", attempt); err != nil {
					t.Fatal(err)
				}
			}
			signed("POST", "/v1/me/orders/"+order+"/payment-refresh", "", 200)
			var retained bool
			if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM jobs WHERE shop=$1 AND id=$2 AND tries=0)", shop, job).Scan(&retained); err != nil || retained != previous {
				t.Fatal("signed refresh scope", retained, err)
			}
		}
		callback := func(status int, form string) {
			request := httptest.NewRequest("POST", "/v1/storefront/return/"+bind.ID+"/"+attempt, strings.NewReader(`{"method":"GET","form":"`+form+`"}`))
			sign(request)
			test(request, status)
		}
		// A terminal result can be replayed, but not from a different host.
		server.Config.Shops[shop].Gateways["parsian"] = Gateway{Merchant: "fixture"}
		if _, err := db.Exec("UPDATE gateway_settings SET fingerprint=$2,provider='parsian' WHERE shop_id=$1", sid, server.Config.Shops[shop].Gateways["parsian"].fingerprint()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE payment_attempts SET provider='parsian',provider_mode='parsian',status='failed' WHERE id=$1", attempt); err != nil {
			t.Fatal(err)
		}
		host = "wrong.example"
		callback(400, "status=success")
		host = "shop.example"
		callback(400, "status=success&status=duplicate")
		callback(200, "status=success")
		callback(200, "status=success")
		logout := httptest.NewRequest("POST", "/v1/storefront/auth/logout", nil)
		logout.Header.Set("X-Session-Token", tokens[0])
		sign(logout)
		test(logout, 200)
		req = httptest.NewRequest("GET", "/v1/storefront/session", nil)
		req.Header.Set("X-Session-Token", tokens[0])
		sign(req)
		test(req, 401)
		local := server.Config.Shops[shop]
		local.BuyerAuth = "built-in"
		local.SMSKey = "fixture"
		local.SMSTemplate = 10
		server.Config.Shops[shop] = local
		// Seed the delivered challenge directly. No external SMS is sent.
		phone := "+989123333333"
		if _, err := db.Exec("INSERT INTO challenges(shop,id,kind,digest,payload,expires) VALUES($1,$2,'sms',$3,'{}',now()+interval '1 minute')", shop, digest(phone), mac(local.Key, phone+"123456")); err != nil {
			t.Fatal(err)
		}
		auth := func(action, body, session string, status int) object {
			t.Helper()
			req := httptest.NewRequest("POST", "/v1/storefront/auth/"+action, strings.NewReader(body))
			if session != "" {
				req.Header.Set("X-Session-Token", session)
			}
			sign(req)
			rec := test(req, status)
			result := object{}
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			return result
		}
		auth("exchange", "{}", "", 401)
		verify := `{"phone":"09123333333","code":"123456"}`
		session := auth("verify", verify, "", 200)["session"].(string)
		auth("verify", verify, "", 401)
		auth("password", `{"password":"fixture-password"}`, session, 200)
		login := `{"phone":"09123333333","password":"fixture-password"}`
		older := auth("login", login, "", 200)["session"].(string)
		auth("password", `{"password":"another-password"}`, session, 200)
		auth("password", `{"password":"rejected-password"}`, older, 401)
		for i := 1; i < buyerPolicy.PasswordAttempts; i++ {
			auth("login", login, "", 401)
		}
		valid := `{"phone":"09123333333","password":"another-password"}`
		auth("login", valid, "", 401)
		if _, err := db.Exec("UPDATE challenges SET expires=now()-interval '1 second' WHERE shop=$1 AND kind='password'", shop); err != nil {
			t.Fatal(err)
		}
		auth("login", valid, "", 200)
		local.BuyerAuth = "custom"
		local.BuyerEndpoint = "https://provider.example/auth"
		local.BuyerSecret = dashboard.Random()
		server.Config.Shops[shop] = local
		original := http.DefaultTransport
		defer func() { http.DefaultTransport = original }()
		http.DefaultTransport = identityTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != local.BuyerEndpoint {
				t.Fatal("unexpected provider")
			}
			data, _ := io.ReadAll(req.Body)
			if !match(req.Header.Get("X-Engine-Signature"), mac(local.BuyerSecret, req.Header.Get("X-Engine-Time")+"."+string(data))) {
				t.Fatal("provider signature")
			}
			var input struct{ Action, Callback string }
			if json.Unmarshal(data, &input) != nil || input.Callback != "https://shop.example/auth/engine/callback" {
				t.Fatal("callback")
			}
			reply := `{"url":"https://provider.example/login"}`
			if input.Action == "custom-return" {
				reply = `{"verified":true,"phone":"09123456788","subject":"fixture"}`
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
		})
		state := auth("custom", "{}", "", 200)["state"].(string)
		result := `{"state":"` + state + `","code":"single-use"}`
		auth("custom-return", result, "", 200)
		auth("custom-return", result, "", 401)
		if _, err := db.Exec("UPDATE dashboard_links SET state='revoked' WHERE id=$1", bind.ID); err != nil {
			t.Fatal(err)
		}
		sign(req)
		test(req, 401)
		return
	}
	contracttest.Buyer(t, contracttest.Fixture{Handler: h, Headers: map[string]string{"Authorization": "Bearer " + a.StorefrontKey, "X-Shop-ID": shop}, Shop: sid, Buyer: tokens[0], Other: tokens[1], Province: "a", City: "b"})
}
