package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"inshopa.ir/engine/providers/snapppay"
	storefronttest "inshopa.ir/engine/storefront/contracttest"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/value"
	"inshopa.ir/engine/dashboard"
	"inshopa.ir/engine/internal/database"
	"inshopa.ir/engine/management/contracttest"
)

func TestStandalone(t *testing.T)           { testCheckout(t, checkoutCase{}) }
func TestDashboardCheckout(t *testing.T)    { testCheckout(t, checkoutCase{dashboard: true}) }
func TestRetryAmountAdmission(t *testing.T) { testCheckout(t, checkoutCase{retry: true}) }
func TestDigiRecovery(t *testing.T) {
	testCheckout(t, checkoutCase{provider: "digipay", gateway: testDigiGateway(), run: testDigi})
}

func TestPaymentBasket(t *testing.T) {
	testCheckout(t, checkoutCase{basket: true, provider: "snapppay", gateway: recoveryGateway(t, "snapppay")})
}

func TestMissingOriginal(t *testing.T) {
	for _, op := range []string{"cancel", "queued-cancel", "local-cancel", "refund", "manual"} {
		t.Run(op, func(t *testing.T) { testCheckout(t, checkoutCase{hold: op}) })
	}
}

type checkoutCase struct {
	hold             string
	basket, refresh  bool
	dashboard, retry bool
	provider         string
	gateway          Gateway
	run              func(*testing.T, *Server, string, string, func() (int, object))
}

func testCheckout(t *testing.T, tc checkoutCase) {
	delegated, retryCase := tc.dashboard, tc.retry
	dsn := os.Getenv("ENGINE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated inshopa_engine_test")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	var name string
	if err = db.QueryRow("select current_database()").Scan(&name); err != nil || name != "inshopa_engine_test" {
		t.Fatal("requires isolated database", err)
	}
	for range 2 {
		if err = database.Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	shop, key, secret := uuid(), id()+id(), id()+id()
	_, err = db.Exec("INSERT INTO engine.shops(id,name) VALUES($1,'test')", shop)
	if err != nil {
		t.Fatal(err)
	}
	var hits, starts, inquiries, refunds, refundChecks atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		raw, _ := io.ReadAll(r.Body)
		var op operation
		if json.Unmarshal(raw, &op) != nil || op.Shop != shop || mac(secret, r.Header.Get("X-Engine-Time")+"."+string(raw)) != r.Header.Get("X-Engine-Signature") {
			w.WriteHeader(403)
			return
		}
		if op.Operation == "start" {
			starts.Add(1)
			w.WriteHeader(503)
			return
		}
		if op.Operation == "refund" || op.Operation == "refund-inquiry" {
			if tc.hold == "refund" {
				if op.OperationID != "refund:queued" || op.Amount != 100 || op.Operation != "refund" {
					t.Error("wrong reviewed refund")
				}
				refunds.Add(1)
				json.NewEncoder(w).Encode(result{OperationID: op.OperationID, Amount: op.Amount, Reference: op.Reference, Outcome: "success"})
				return
			}
			if (op.OperationID != "refund:refund1" && op.OperationID != "refund:refund-race") || op.Amount != 11000 {
				t.Error("wrong refund identity")
			}
			if op.Operation == "refund" {
				refunds.Add(1)
				w.WriteHeader(503)
				return
			}
			refundChecks.Add(1)
		}
		outcome := "success"
		if !delegated && op.Operation == "inquiry" {
			if inquiries.Add(1) == 1 {
				outcome = "failed"
			} else if op.Reference != "verified-"+op.Attempt || len(op.Return) > 0 {
				t.Error("late inquiry replaced saved evidence")
			}
		}
		json.NewEncoder(w).Encode(result{OperationID: op.OperationID, Amount: op.Amount, Reference: "verified-" + op.Attempt, Outcome: outcome})
	}))
	defer endpoint.Close()
	cfg := Config{PublicURL: "http://localhost:8080", Shops: map[string]Shop{shop: {
		Key: key, StorefrontKey: id() + id(), IdentityIssuer: "example", Shipping: orders.ReadShippingRecord{OriginProvince: "a", OriginCity: "b", LocalFeeIrr: 100},
		Cities: map[string][]string{"a": {"b"}}, Gateways: map[string]Gateway{"custom": {Secret: secret, Endpoint: endpoint.URL, Inquiry: true, Refund: tc.hold != "manual", Cancel: tc.hold == "cancel" || tc.hold == "queued-cancel"}, "saman": {Sandbox: true}},
	}}}
	if retryCase {
		cfg.Shops[shop].Gateways["payping"] = Gateway{Merchant: id()}
	}
	if tc.provider != "" {
		cfg.PublicURL = "https://test.example"
		cfg.Shops[shop].Gateways[tc.provider] = tc.gateway
	}
	storage := os.Getenv("ENGINE_TEST_S3")
	if tc.run != nil || tc.basket || tc.refresh {
		storage = ""
	}
	if storage != "" {
		cfg.Storage = Storage{Endpoint: storage, Region: "us-east-1", Bucket: "enginetest", AccessKey: id(), SecretKey: id()}
		if os.Getenv("TEST_S3_ACCESS_KEY") != "" {
			cfg.Storage.AccessKey = os.Getenv("TEST_S3_ACCESS_KEY")
			cfg.Storage.SecretKey = os.Getenv("TEST_S3_SECRET_KEY")
		}
		if e := InitBucket(ctx, cfg.Storage); e != nil {
			t.Fatal(e)
		}
	}
	s, e := New(db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	cart := "/v1/me/carts/" + shop
	visit := func(method, path, sess, idem string, body object) (int, object) {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+cfg.Shops[shop].StorefrontKey)
		req.Header.Set("X-Shop-ID", shop)
		req.Header.Set("X-Session-Token", sess)
		req.Header.Set("Idempotency-Key", idem)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		var got object
		json.Unmarshal(rec.Body.Bytes(), &got)
		return rec.Code, got
	}
	offerCalls := 0
	offerState := "yes"
	eligibility := func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/oauth/token") {
			return reply(`{"access_token":"test"}`)
		}
		if req.URL.Path != "/api/online/offer/v1/eligible" || tc.basket && req.URL.Query().Get("amount") != "40100" {
			t.Fatal(req.URL)
		}
		offerCalls++
		switch offerState {
		case "no":
			return reply(`{"successful":true,"response":{"eligible":false}}`)
		case "error":
			return nil, invalid
		}
		return reply(`{"successful":true,"response":{"eligible":true,"title_message":"test","description":"test"} }`)
	}
	if tc.provider == "snapppay" {
		s.paymentTransport = paymentTransport(eligibility)
	}
	quote := func(sess string, dest object) string {
		t.Helper()
		code, res := visit("POST", cart+"/shipping-quotes", sess, "", dest)
		if code != 201 {
			t.Fatal(code, res)
		}
		q := res["quote"].(object)
		if tc.provider == "snapppay" && q["snapppay_offer"].(object)["eligible"] != true {
			t.Fatal(q)
		}
		return q["id"].(string)
	}
	call := func(action, sess string, body object) (int, object) {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "/v1/"+action, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("X-Shop-ID", shop)
		req.Header.Set("X-Session", sess)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		var got object
		json.Unmarshal(rec.Body.Bytes(), &got)
		return rec.Code, got
	}
	ok := func(action, sess string, body object) object {
		t.Helper()
		code, res := call(action, sess, body)
		if code != 200 {
			t.Fatalf("%s status %d %v", action, code, res)
		}
		return res
	}
	if storage != "" {
		image := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAAB"
		testShop := s.Config.Shops[shop]
		testShop.Limits.Storage = 24
		s.Config.Shops[shop] = testShop
		k := ok("upload", "", object{"data": image})["key"]
		if code, _ := call("upload", "", object{"data": image}); code != 409 {
			t.Fatalf("storage quota %d", code)
		}
		testShop.Limits.Storage = 0
		s.Config.Shops[shop] = testShop
		if ok("media", "", object{"key": k})["data"] != image {
			t.Fatal("storage mismatch")
		}
	}
	var variant string
	put := func(price int) {
		t.Helper()
		if variant != "" {
			if _, e := db.Exec("UPDATE product_variants SET price_irr=$3, stock_available=1 WHERE shop_id=$1 AND id=$2", shop, variant, price); e != nil {
				t.Fatal(e)
			}
			return
		}
		raw, _ := json.Marshal(object{"title": "Book", "status": "published", "price_irr": price, "stock_available": 1})
		req := httptest.NewRequest("POST", "/v1/shops/"+shop+"/products", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		var created struct {
			Variant struct{ ID string } `json:"default_variant"`
		}
		if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &created) != nil || created.Variant.ID == "" {
			t.Fatal(rec.Code, rec.Body.String())
		}
		variant = created.Variant.ID
		before := s.Config.Shops[shop]
		limited := before
		limited.Limits.Products = 1
		s.Config.Shops[shop] = limited
		req = httptest.NewRequest("POST", "/v1/shops/"+shop+"/products", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+key)
		rec = httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code < 400 || rec.Code >= 500 || !strings.Contains(rec.Body.String(), "PRODUCT_LIMIT") {
			t.Fatal("product quota", rec.Code, rec.Body.String())
		}
		s.Config.Shops[shop] = before

	}
	if tc.run == nil && !tc.basket && !tc.refresh {
		// Seed only the delivery boundary. Verification, linking, password hashing
		// and all sessions run through the same HTTP handlers as a shop.
		phone := "+989120001122"
		otp := func(token string) object {
			t.Helper()
			code := "432987"
			if _, e := db.Exec("INSERT INTO engine.challenges(shop,id,kind,digest,payload,expires) VALUES($1,$2,'sms',$3,'{}',now()+interval '1 minute')", shop, digest(phone), mac(key, phone+code)); e != nil {
				t.Fatal(e)
			}
			v := ok("verify", token, object{"phone": phone, "code": code})
			if status, _ := call("verify", "", object{"phone": phone, "code": code}); status != 401 {
				t.Fatal("OTP reuse")
			}
			return v
		}
		unverified := ok("identity", "", object{"identity": claims{Issuer: "example", Subject: id()}})
		session := unverified["session"].(string)
		if status, _ := visit("POST", cart+"/checkout", session, "no-phone", object{"payment_method": "custom", "quote_id": "q"}); status != 403 {
			t.Fatal("unverified checkout", status)
		}
		linked := otp(session)
		if linked["buyer"] != unverified["buyer"] {
			t.Fatal("link created a duplicate")
		}
		pass := id()
		ok("password", linked["session"].(string), object{"password": pass})
		if otp("")["buyer"] != linked["buyer"] || ok("login", "", object{"phone": phone, "password": pass})["buyer"] != linked["buyer"] {
			t.Fatal("password or identity lost")
		}
		if code, _ := call("identity", "", object{"identity": claims{Issuer: "different", Subject: id()}}); code != 401 {
			t.Fatal("issuer accepted")
		}

	}
	if retryCase {
		put(10001)
	} else {
		put(10000)
	}
	if _, err = db.Exec("INSERT INTO stock_alert_rules(shop_id,variant_id,threshold) VALUES($1,$2,0)", shop, variant); err != nil {
		t.Fatal(err)
	}
	if retryCase {
		store := commercepg.New(db)
		items, err := store.Sitemap(ctx, shop)
		if err != nil || len(items) != 1 || items[0].Images == nil || len(items[0].Images) != 0 {
			t.Fatal("empty gallery", items, err)
		}
		other := uuid()
		if found, err := store.ProductBelongsToShop(ctx, other, items[0].ID); err != nil || found {
			t.Fatal("foreign product", found, err)
		}
		if _, err := store.LockAlertRule(ctx, other, variant); err != value.Missing {
			t.Fatal("foreign stock rule", err)
		}
		setup, err := store.ShopSetup(ctx, shop)
		if err != nil || !setup.ProductsReady || !setup.ShippingReady || setup.Province != "a" || setup.City != "b" {
			t.Fatal("setup", setup, err)
		}
	}
	var otherVariant string
	if tc.basket {
		if _, err = db.Exec("UPDATE products SET snapppay_category='special',snapppay_commission_type=203,digipay_brand='Brand',digipay_product_type=2 WHERE shop_id=$1", shop); err != nil {
			t.Fatal(err)
		}
		otherVariant = variant
		variant = ""
		put(30000)
	}
	sessions := []string{}
	quotes := []string{}
	dest := object{"destination": object{"full_name": "Test Buyer", "province_id": "a", "city_id": "b", "postal_code": "1234567890", "address": "A valid street address"}}
	for i := range 2 {
		session := ok("identity", "", object{"identity": claims{"example", id(), fmt.Sprintf("+98912123456%d", i), true}})["session"].(string)
		sessions = append(sessions, session)
		if code, v := visit("PUT", cart+"/items/"+variant, session, "", object{"quantity": 1}); code != 200 {
			t.Fatal(code, v)
		}
		if tc.basket {
			if code, v := visit("PUT", cart+"/items/"+otherVariant, session, "", object{"quantity": 1}); code != 200 {
				t.Fatal(code, v)
			}
		}
		quotes = append(quotes, quote(session, dest))
	}
	if tc.basket {
		var issued int
		var first []snapppay.Item
		s.paymentTransport = paymentTransport(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/api/online/payment/v1/token":
				issued++
				var in snapppay.Purchase
				if err := json.NewDecoder(req.Body).Decode(&in); err != nil || in.Amount != 40100 || len(in.Carts) != 1 || in.Carts[0].Shipping != 100 || len(in.Carts[0].Items) != 2 {
					t.Fatal(in, err)
				}
				items := in.Carts[0].Items
				for _, x := range items {
					if x.Amount == 10000 && x.Category == "special" && x.Commission == 203 || x.Amount == 30000 && x.Category == "books" && x.Commission == 100 {
						continue
					}
					t.Fatal(x)
				}
				if issued == 1 {
					first = items
					return reply(`{"successful":false}`)
				}
				if !slices.Equal(items, first) {
					t.Fatal("basket changed")
				}
				return reply(`{"successful":true,"response":{"paymentToken":"basket","paymentPageUrl":"https://api.snapppay.ir/pay/session-1"}}`)
			case "/api/online/offer/v1/eligible":
				return eligibility(req)
			default:
				if strings.HasSuffix(req.URL.Path, "/oauth/token") {
					return reply(`{"access_token":"test"}`)
				}
				t.Fatal(req.URL.Path)
				return nil, invalid
			}
		})
		if _, err = db.Exec("UPDATE checkout_quotes SET expires_at=now() WHERE id=$1", quotes[0]); err != nil {
			t.Fatal(err)
		}
		status, changed := visit("POST", cart+"/checkout", sessions[0], "changed-basket", object{"quote_id": quotes[0], "payment_method": "snapppay"})
		if status != 409 || offerCalls != 3 || issued != 0 {
			t.Fatal(status, changed, offerCalls)
		}
		replacement := changed["error"].(object)["details"].(object)["quote"].(object)
		if replacement["snapppay_offer"].(object)["title_message"] != "test" {
			t.Fatal(replacement)
		}
		quotes[0] = replacement["id"].(string)
		code, v := visit("POST", cart+"/checkout", sessions[0], "first-basket", object{"quote_id": quotes[0], "payment_method": "snapppay"})
		if code != 200 || v["payment_status"] != "failed" {
			t.Fatal(code, v)
		}
		order := v["order_id"].(string)
		if _, err = db.Exec("UPDATE products SET snapppay_category='changed',digipay_brand='changed' WHERE shop_id=$1", shop); err != nil {
			t.Fatal(err)
		}
		store := commercepg.New(db)
		if _, err = store.PaymentBasket(ctx, uuid(), order, ""); err == nil {
			t.Fatal("foreign order")
		}
		b, err := store.PaymentBasket(ctx, shop, order, "books")
		if err != nil || len(b.Lines) != 2 {
			t.Fatal(err, b)
		}
		seen := map[string]bool{}
		for _, line := range b.Lines {
			if seen[line.Variant] {
				t.Fatal("duplicate", line)
			}
			seen[line.Variant] = true
			switch line.Variant {
			case otherVariant:
				if line.Brand != "Brand" || line.ProductType != 2 || line.Category != "special" || line.Commission != 203 || line.Price != 10000 {
					t.Fatal(line)
				}
			case variant:
				if line.Brand != "" || line.ProductType != 0 || line.Category != "books" || line.Commission != 100 || line.Price != 30000 {
					t.Fatal(line)
				}
			default:
				t.Fatal("unexpected variant", line)
			}
		}
		code, detail := visit("GET", "/v1/me/orders/"+order, sessions[0], "", nil)
		if detail["snapppay_offer"].(object)["description"] != "test" || offerCalls != 5 {
			t.Fatal(detail, offerCalls)
		}
		for _, offerState = range []string{"no", "error"} {
			status, res := visit("GET", "/v1/me/orders/"+order, sessions[0], "", nil)
			if status != 200 || res["snapppay_offer"] != nil || fmt.Sprint(res["retry_methods"]) != "[custom saman]" {
				t.Fatal(status, res)
			}
		}
		offerState = "yes"
		beforeRetry := offerCalls
		snap, _ := detail["snapshot"].(object)
		items, _ := snap["items"].([]any)
		if _, leaked := snap["_gateway"]; code != 200 || leaked || len(items) != 2 {
			t.Fatal("buyer snapshot", code, leaked, len(items))
		}
		for range 2 {
			code, v = visit("POST", "/v1/me/orders/"+order+"/payment-attempts", sessions[0], "retry-basket", object{"payment_method": "snapppay"})
			if code != 200 || v["payment_status"] != "pending" {
				t.Fatal(code, v)
			}
		}
		if issued != 2 || offerCalls-beforeRetry != 1 {
			t.Fatal(issued)
		}
		return
	}
	if !delegated && !retryCase && tc.run == nil {
		t.Run("buyer session isolation", func(t *testing.T) {
			for _, token := range []string{key, cfg.Shops[shop].StorefrontKey} {
				if status, _ := visit("GET", cart, token, "", nil); status != 401 {
					t.Fatalf("service key as buyer: %d", status)
				}
			}
			for _, token := range []string{sessions[0], cfg.Shops[shop].StorefrontKey} {
				req := httptest.NewRequest("GET", "/v1/shops/"+shop+"/orders", nil)
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("X-Shop-ID", shop)
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, req)
				if rec.Code != 401 {
					t.Fatalf("buyer as seller: %d", rec.Code)
				}
			}
			fresh := ok("identity", "", object{"identity": claims{"example", id(), "+989129999999", true}})["session"].(string)
			req := httptest.NewRequest("GET", cart, nil)
			req.Header.Set("X-Session-Token", fresh)
			r := request{Server: s, Request: req, shop: shop, scope: shop}
			actor, err := r.actor()
			if err != nil {
				t.Fatal(err)
			}
			r.scope = uuid()
			if _, err = r.actor(); err != unauthorized {
				t.Fatal("other shop scope", err)
			}
			r.scope = shop
			binding := id()
			if _, err = db.Exec("INSERT INTO dashboard_links(id,shop,platform,revision,base,issuer_key,state,expires_at,storefront) VALUES($1,$2,$3,1,$4,$5,'active',now(),true)", binding, shop, uuid(), cfg.PublicURL, dashboard.Public(dashboard.Private(dashboard.Random()))); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("UPDATE engine.sessions SET storefront_link=$3, storefront_host='example.org' WHERE shop=$1 AND digest=$2", shop, digest(fresh), binding); err != nil {
				t.Fatal(err)
			}
			if err = actor.Within(ctx, func(*request) error { t.Fatal("origin changed before mutation"); return nil }); err != unauthorized {
				t.Fatal("revalidation", err)
			}
			if status, _ := call("session", fresh, nil); status != 401 {
				t.Fatal("wrong session origin", status)
			}
			for _, claim := range []dashboard.Claims{{ID: binding, Host: "other.example"}, {ID: "other", Host: "example.org"}} {
				r.buyerGrant = &claim
				if _, err = r.actor(); err != unauthorized {
					t.Fatal("wrong host or link", err)
				}
			}
			r.buyerGrant = &dashboard.Claims{ID: binding, Host: "example.org"}
			if _, err = r.actor(); err != nil {
				t.Fatal("bound buyer", err)
			}
		})
	}
	if tc.refresh {
		storefronttest.BuyerRefresh(t, storefronttest.RefreshFixture{
			DB: db, Origin: cfg.PublicURL, Leased: true,
			Schedule: func(id string) {
				if _, err := db.Exec(`INSERT INTO jobs(shop,id,kind,payload,due) VALUES($1,$2,'payment','{}',now())`, shop, "payment-"+id); err != nil {
					t.Fatal(err)
				}
			},
			Install: func(rt http.RoundTripper) { s.paymentTransport = rt },
			Checkout: func() map[string]any {
				_, o := visit("POST", cart+"/checkout", sessions[0], "refresh-order", object{"quote_id": quotes[0], "payment_method": tc.provider})
				return o
			},
			Refresh: func(order string, other bool) int {
				token := sessions[0]
				if other {
					token = sessions[1]
				}
				status, _ := visit("POST", "/v1/me/orders/"+order+"/payment-refresh", token, "", nil)
				return status
			},
			Bind: func(aid, ref string) bool {
				r := &request{Server: s, Request: httptest.NewRequest("POST", "/", nil), shop: shop, config: cfg.Shops[shop]}
				a, status, err := r.load(aid)
				return err == nil && r.manualZibalReference(a, status, url.Values{"trackId": {ref}}) == nil
			},
			Worker: func(aid string) {
				r := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: cfg.Shops[shop]}
				r.process("payment", aid)
			},
			Move: func() func() {
				prev := s.Config.PublicURL
				s.Config.PublicURL = "https://replacement.example"
				return func() { s.Config.PublicURL = prev }
			},
			Hold: func(aid string) func() {
				update := func(sql string) {
					result, err := db.Exec(sql, shop, "payment-"+aid)
					if err != nil {
						t.Fatal(err)
					}
					if n, _ := result.RowsAffected(); n != 1 {
						t.Fatal("missing job")
					}
				}
				update("UPDATE jobs SET due=now()+interval '1 hour' WHERE shop=$1 AND id=$2")
				return func() { update("UPDATE jobs SET due=now() WHERE shop=$1 AND id=$2 AND due>now()") }
			},
		})
		return
	}
	if tc.run != nil {
		if tc.provider == "digipay" {
			if _, err = db.Exec("UPDATE products SET digipay_brand='Original',digipay_product_type=2 WHERE shop_id=$1", shop); err != nil {
				t.Fatal(err)
			}
		}
		tc.run(t, s, shop, key, func() (int, object) {
			return visit("POST", cart+"/checkout", sessions[0], "recovery-order", object{"quote_id": quotes[0], "payment_method": tc.provider})
		})
		return
	}
	if retryCase {
		// The price plus local delivery is 10101 IRR. PayPing requires whole tomans.
		counts := func() [3]int {
			t.Helper()
			var n [3]int
			if err := db.QueryRow(`SELECT (SELECT count(*) FROM orders WHERE shop_id=$1::uuid),
   (SELECT count(*) FROM payment_attempts WHERE shop_id=$1::uuid),
   (SELECT count(*) FROM engine.jobs WHERE shop=$1::uuid::text)`, shop).Scan(&n[0], &n[1], &n[2]); err != nil {
				t.Fatal(err)
			}
			return n
		}
		checkRejected := func(path string, body object) {
			t.Helper()
			before := counts()
			status, v := visit("POST", path, sessions[0], "pay-bad-01", body)
			fault, _ := v["error"].(object)
			if status != 422 || fault["code"] != "PAYMENT_AMOUNT_UNSUPPORTED" || counts() != before {
				t.Fatal("invalid amount", status, v, before, counts())
			}
		}
		checkRejected(cart+"/checkout", object{"quote_id": quotes[0], "payment_method": "payping"})
		status, out := visit("POST", cart+"/checkout", sessions[0], "sandbox-order", object{"quote_id": quotes[0], "payment_method": "saman"})
		if status != 200 {
			t.Fatal(status, out)
		}
		bankReq := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: cfg.Shops[shop]}
		loaded, _, loadErr := bankReq.load(out["attempt_id"].(string))
		var persisted int64
		if err := db.QueryRow("SELECT bank_order_id FROM payment_attempts WHERE id=$1", loaded.Attempt).Scan(&persisted); loadErr != nil || err != nil || persisted <= 0 || loaded.BankOrder != persisted {
			t.Fatal("bank order changed", loadErr, err)
		}

		ok("payment-review", "", object{"attempt": out["attempt_id"], "outcome": "failed"})
		path := "/v1/me/orders/" + out["order_id"].(string)
		status, detail := visit("GET", path, sessions[0], "", nil)
		methods, _ := detail["retry_methods"].([]any)
		if status != 200 || !slices.Contains(methods, any("saman")) || !slices.Contains(methods, any("custom")) || slices.Contains(methods, any("payping")) {
			t.Fatal(status, methods, detail["error"])
		}
		path += "/payment-attempts"
		checkRejected(path, object{"payment_method": "payping"})
		retry := func(method string) (int, object) {
			return visit("POST", path, sessions[0], "retry-0001", object{"payment_method": method})
		}
		status, next := retry("custom")
		if status != 202 || next["attempt_id"] == out["attempt_id"] || next["provider"] != "custom" {
			t.Fatal(status, next)
		}
		after := counts()
		if code, v := retry("custom"); code != 202 || v["attempt_id"] != next["attempt_id"] {
			t.Fatal("replay", code, v)
		}
		if code, _ := retry("saman"); code != 409 || counts() != after || starts.Load() != 1 {
			t.Fatal("conflicting retry", code, after, counts(), starts.Load())
		}
		// Tie two real attempts in a rollback-only transaction.
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		order := out["order_id"].(string)
		var buyer string
		if err := tx.QueryRowContext(ctx, "SELECT buyer_user_id FROM orders WHERE shop_id=$1 AND id=$2", shop, order).Scan(&buyer); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE payment_attempts SET created_at=now(),status='pending' WHERE shop_id=$1 AND order_id=$2", shop, order); err != nil {
			t.Fatal(err)
		}
		store := commercepg.New(tx)
		first, second := out["attempt_id"].(string), next["attempt_id"].(string)
		high, low := max(first, second), min(first, second)
		wantProvider := "custom"
		if high == first {
			wantProvider = "saman"
		}
		if got, err := store.LastAttemptProvider(ctx, orders.LastAttemptProviderInput{OrderID: order}); err != nil || got != wantProvider {
			t.Fatal("provider", got, err)
		}
		if got, provider, err := store.CancellationAttempt(ctx, shop, order); err != nil || got != high || provider != wantProvider {
			t.Fatal("cancel", got, provider, err)
		}
		if got, err := store.BuyerRefreshAttempts(ctx, shop, buyer, order, cfg.PublicURL); err != nil || len(got) != 2 || got[0].ID != high || got[1].ID != low {
			t.Fatal("refresh tie", got, err)
		}
		if got, err := store.BuyerRefreshAttempts(ctx, shop, uuid(), order, cfg.PublicURL); err != nil || len(got) != 0 {
			t.Fatal("foreign buyer", err)
		}
		if _, _, err := store.CancellationAttempt(ctx, uuid(), order); err != value.Missing {
			t.Fatal("foreign shop", err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE payment_attempts SET status='failed' WHERE id=$1", high); err != nil {
			t.Fatal(err)
		}
		if got, err := store.BuyerRefreshAttempts(ctx, shop, buyer, order, cfg.PublicURL); err != nil || len(got) != 1 || got[0].ID != low {
			t.Fatal("refresh status", got, err)
		}
		if got, _, err := store.CancellationAttempt(ctx, shop, order); err != nil || got != high {
			t.Fatal("cancel status", got, err)
		}
		return
	}
	put(11000)
	checkout := func(i int) (int, object) {
		return visit("POST", cart+"/checkout", sessions[i], "purchase", object{"quote_id": quotes[i], "payment_method": "custom"})
	}
	if code, _ := checkout(0); code != 409 {
		t.Fatalf("stale quote %d", code)
	}
	for i := range 2 {
		quotes[i] = quote(sessions[i], dest)
	}
	type answer struct {
		i, code int
		v       object
	}
	ch := make(chan answer, 2)
	for i := range 2 {
		go func() { code, v := checkout(i); ch <- answer{i, code, v} }()
	}
	win, lose := <-ch, <-ch
	if win.code != 202 {
		win, lose = lose, win
	}
	if win.code != 202 || lose.code != 409 {
		t.Fatalf("concurrent checkout %v %v", win, lose)
	}
	if win.v["payment_status"] != "unknown" || starts.Load() != 1 {
		t.Fatal("initiation should be ambiguous", win.v)
	}
	aid := win.v["attempt_id"].(string)
	if code, v := checkout(win.i); code != 202 || v["attempt_id"] != aid || starts.Load() != 1 {
		t.Fatal("checkout replay")
	}
	// Recreate host using the same durable state, without a central login service.
	s, e = New(db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	ok("session", sessions[win.i], object{})
	run := func(kind, key string) {
		t.Helper()
		if _, e := db.Exec("UPDATE engine.jobs SET due=now() WHERE shop=$1 AND id=$2", shop, kind+"-"+key); e != nil {
			t.Fatal(e)
		}
		r := &request{Server: s, Request: httptest.NewRequest("POST", "/", nil), shop: shop, config: cfg.Shops[shop]}
		r.process(kind, key)
	}
	gates := cfg.Shops[shop].Gateways
	original := gates["custom"]
	other := original
	other.Secret = id() + id()
	other.Cancel = !original.Cancel
	other.Refund = !original.Refund
	if strings.HasSuffix(tc.hold, "cancel") {
		if _, err := db.Exec("UPDATE payment_attempts SET status='pending' WHERE id=$1", aid); err != nil {
			t.Fatal(err)
		}
		before := hits.Load()
		gates["custom"] = other
		cancel := func() {
			if code, v := visit("POST", "/v1/me/orders/"+win.v["order_id"].(string)+"/cancellation", sessions[win.i], "cancel", nil); code != 200 {
				t.Fatal(code, v)
			}
		}
		if tc.hold == "queued-cancel" {
			gates["custom"] = original
		}
		cancel()
		gates["custom"] = other
		run("cancel", aid)
		gates["custom"] = original
		run("cancel", aid)
		var held bool
		if err := db.QueryRow("SELECT status='pending' AND EXISTS(SELECT 1 FROM payment_operation_reviews WHERE attempt_id=$1 AND operation='cancel' AND reviewed_at IS NULL) FROM payment_attempts WHERE id=$1", aid).Scan(&held); err != nil || !held || hits.Load() != before {
			t.Fatal("cancel review", err, held, hits.Load())
		}
		storefronttest.Review(t, db, shop, aid, "cancel")
		run("cancel", aid)
		run("cancel", aid)
		var jobs int
		if original.Cancel {
			before++
		}
		if err := db.QueryRow("SELECT count(*) FROM jobs WHERE shop=$1 AND id=$2", shop, "cancel-"+aid).Scan(&jobs); err != nil || jobs != 0 || hits.Load() != before {
			t.Fatal("cancel after review", jobs, err, hits.Load(), before)
		}
		return
	}
	run("payment", aid)
	run("payment", aid)
	if !delegated {
		var status string
		if err := db.QueryRow("SELECT status FROM payment_attempts WHERE id=$1", aid).Scan(&status); err != nil || status != "failed" || inquiries.Load() != 1 {
			t.Fatal("failed attempt should wait for late callback", status, err)
		}
	}
	for range 2 {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/return/"+shop+"/"+aid+"?reference=not-evidence", nil))
		if rec.Code != 200 {
			t.Fatal("callback", rec.Code)
		}
	}
	if !delegated && inquiries.Load() != 2 {
		t.Fatal("expected one late inquiry", inquiries.Load())
	}
	var charge string
	var stock, held int
	err = db.QueryRow("SELECT c.id,v.stock_available,(select coalesce(sum(quantity),0) from inventory_reservations where variant_id=v.id and status='held') FROM verified_charges c JOIN product_variants v ON c.shop_id=v.shop_id WHERE c.shop_id=$1 AND c.attempt_id=$2 AND c.disposition='accepted'", shop, aid).Scan(&charge, &stock, &held)
	if err != nil || stock != 0 || held != 0 || starts.Load() != 1 {
		t.Fatal("settlement", err, stock, held)
	}
	if tc.hold == "manual" {
		gates["custom"] = other
		ok("refund", "", object{"charge": charge, "amount": 100, "key": "manual"})
		gates["custom"] = original
		run("refund", "manual")
		if code, _ := call("refund-confirm", "", object{"outcome": "success", "key": "manual"}); code != 409 {
			t.Fatal(code)
		}
		storefronttest.Review(t, db, shop, aid, "refund:manual")
		run("refund", "manual")
		ok("refund-confirm", "", object{"outcome": "success", "key": "manual"})
		if refunds.Load() != 0 {
			t.Fatal("manual sent to gateway")
		}
		return
	}
	if tc.hold == "refund" {
		before := hits.Load()
		for _, k := range []string{"queued", "missing"} {
			if k == "missing" {
				gates["custom"] = other
			}
			input := object{"charge": charge, "amount": 100, "key": k}
			ok("refund", "", input)
			gates["custom"] = other
			run("refund", k)
			gates["custom"] = original
			ok("refund", "", input)
			run("refund", k)
			if v := ok("refund-status", "", object{"key": k}); v["status"] != "held" || v["reason"] != "original_credentials_unavailable" {
				t.Fatal(v)
			}
		}
		var actual int
		if err := db.QueryRow("SELECT count(*) FROM settled_refunds WHERE payment_attempt_id=$1", aid).Scan(&actual); err != nil || actual != 0 || hits.Load() != before {
			t.Fatal(actual, err, hits.Load())
		}
		storefronttest.Review(t, db, shop, aid, "refund:queued")
		for range 2 {
			run("refund", "queued")
			run("refund", "missing")
		}
		if v := ok("refund-status", "", object{"key": "missing"}); v["status"] != "held" {
			t.Fatal(v)
		}
		if err := db.QueryRow("SELECT coalesce(sum(amount_irr),0) FROM settled_refunds WHERE payment_attempt_id=$1", aid).Scan(&actual); err != nil || actual != 100 || hits.Load() != before+1 || refunds.Load() != 1 {
			t.Fatal("review isolation", actual, err, hits.Load(), refunds.Load())
		}
		return
	}
	var alerts int
	if err = db.QueryRow("SELECT count(*) FROM commerce_events WHERE shop_id=$1 AND kind='inventory.low' AND resource_id=$2", shop, variant).Scan(&alerts); err != nil || alerts != 1 {
		t.Fatal("inventory event", err, alerts)
	}
	var paidEvents int
	if err = db.QueryRow("SELECT count(*) FROM commerce_events WHERE shop_id=$1 AND kind='order.paid' AND resource_id=$2", shop, win.v["order_id"]).Scan(&paidEvents); err != nil || paidEvents != 1 {
		t.Fatal("payment event", err, paidEvents)
	}
	issuer := dashboard.Private(dashboard.Random())
	link := dashboard.Binding{ID: uuid(), Platform: uuid(), Base: "https://engine.example", Shop: shop, Revision: 7}
	if delegated {
		if _, err = db.Exec("INSERT INTO dashboard_links(id,shop,platform,revision,base,issuer_key,state,expires_at) VALUES($1,$2,$3,$4,$5,$6,'active',now())", link.ID, shop, link.Platform, link.Revision, link.Base, dashboard.Public(issuer)); err != nil {
			t.Fatal(err)
		}
	}
	seller := func(method, path string, body object, want int) object {
		t.Helper()
		buf, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/v1/shops/"+shop+path, bytes.NewReader(buf))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Idempotency-Key", "return-key")
		if delegated {
			c := dashboard.Claims{Binding: link, Kind: "request", Actor: "tracker", Method: method, Target: path, Operation: dashboard.Operation(method, path), Body: dashboard.Hash(buf), Idempotency: "return-key"}
			if method != "GET" {
				c.Fresh = true
				c.Delivery = true
				c.Actor = "manager"
			}
			req.Header.Set("Authorization", "Dashboard "+dashboard.Sign(issuer, c, 30*time.Second))
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		var got object
		if rec.Code != want || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
			t.Fatal(method, path, rec.Code, rec.Body.String())
		}
		return got
	}
	orderPath := "/orders/" + win.v["order_id"].(string)
	detail := seller("GET", orderPath, nil, 200)
	if delegated && (len(detail["buyer"].(object)) != 0 || len(detail["snapshot"].(object)) != 0) {
		t.Fatal("tracker received delivery details")
	}
	if detail["status"] != "paid" {
		t.Fatal("missing seller payment")
	}
	seller("PATCH", orderPath+"/fulfillment", object{"status": "processing", "expected": object{"status": "pending", "tracking": ""}}, 200)
	seller("POST", "/gateway-versions", object{"provider": "saman", "test_mode": true}, 201)
	seller("PATCH", "/payment-methods/saman", object{"enabled": false}, 200)
	s, e = New(db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	for _, item := range seller("GET", "/gateway-versions", nil, 200)["payment_methods"].([]any) {
		if row := item.(object); row["provider"] == "saman" && row["enabled"] != false {
			t.Fatal("overwritten settings")
		}
	}
	seller("PATCH", "/payment-methods/saman", object{"enabled": true}, 200)
	refund := func(i int) (int, object) {
		return visit("POST", "/v1/me"+orderPath+"/refund-requests", sessions[i], "customer-1", object{"requested_amount_irr": 100, "reason": "damaged"})
	}
	if code, _ := refund(lose.i); code != 404 {
		t.Fatal("other buyer request", code)
	}
	code, v := refund(win.i)
	if code != 201 {
		t.Fatal(code, v)
	}
	rid := v["id"].(string)
	if code, v := refund(win.i); code != 200 || v["id"] != rid {
		t.Fatal("refund replay", code, v)
	}
	var workflow string
	if err := db.QueryRow(`UPDATE order_support_workflows SET submitted_at=now()-interval '4 days',response_due_at=now()-interval '2 days',escalation_due_at=now()-interval '1 day' WHERE refund_request_id=$1 RETURNING id`, rid).Scan(&workflow); err != nil {
		t.Fatal(err)
	}
	run("refund-deadline", workflow)
	var detected bool
	if err := db.QueryRow("SELECT response_overdue_at>response_due_at FROM order_support_workflows WHERE id=$1", workflow).Scan(&detected); err != nil || !detected {
		t.Fatal("deadline not recorded", err)
	}
	seller("PATCH", "/refund-requests/"+rid, object{"action": "approve", "approved_amount_irr": 100, "response": "approved"}, 200)
	record := object{"action": "record_return", "returned_amount_irr": 100, "external_namespace": "manual", "external_reference": "return-id", "response": "returned"}
	for i := range 2 {
		if seller("PATCH", "/refund-requests/"+rid, record, 200)["replayed"] != (i == 1) {
			t.Fatal("duplicate return")
		}
	}
	if code, _ := call("refund", "", object{"charge": charge, "amount": 11100, "key": "overrun"}); code != 409 {
		t.Fatal("manual refund not counted")
	}
	type reservation struct {
		key  string
		code int
	}
	startRefund := make(chan struct{})
	reservations := make(chan reservation, 2)
	for _, id := range []string{"refund1", "refund-race"} {
		go func() {
			<-startRefund
			status, _ := call("refund", "", object{"charge": charge, "amount": 11000, "key": id})
			reservations <- reservation{id, status}
		}()
	}
	close(startRefund)
	first, second := <-reservations, <-reservations
	if first.code != 200 {
		first, second = second, first
	}
	if first.code != 200 || second.code != 409 {
		t.Fatal("concurrent reservations", first, second)
	}
	refundKey := first.key
	checkRefund := func(want int64) {
		t.Helper()
		report, err := commercepg.New(db).Overview(ctx, shop)
		if err != nil || report.Summary.ClosedAfterPayment != want {
			t.Fatalf("closed after refund: %d want %d err %v", report.Summary.ClosedAfterPayment, want, err)
		}
		var mode string
		if err = db.QueryRow("SELECT provider_mode FROM payment_attempts WHERE id=(SELECT attempt_id FROM verified_charges WHERE id=$1)", charge).Scan(&mode); err != nil || mode != "custom" {
			t.Fatal(mode, err)
		}
	}
	checkRefund(0)
	if code, _ := call("refund", "", object{"charge": charge, "amount": 1, "key": "reserved"}); code != 409 {
		t.Fatal("reservation ignored")
	}
	run("refund", refundKey)
	checkRefund(0)
	run("refund", refundKey)
	run("refund", refundKey)
	if refunds.Load() != 1 || refundChecks.Load() != 1 {
		t.Fatal("refund replay", refunds.Load(), refundChecks.Load())
	}
	checkRefund(1)
	if v := ok("refund-status", "", object{"key": refundKey}); v["status"] != "success" {
		t.Fatal("refund", v)
	}
	if code, _ := call("refund", "", object{"charge": charge, "amount": 1, "key": "refund2"}); code != 409 {
		t.Fatal("refund cap")
	}
	// Expiry releases once. A late successful charge with no remaining stock
	// must not mark the original order as paid.
	put(11000)
	expiredQuote := quote(sessions[lose.i], dest)
	code, lateResult := visit("POST", cart+"/checkout", sessions[lose.i], "late-order", object{"quote_id": expiredQuote, "payment_method": "saman"})
	if code != 200 {
		t.Fatal(code, lateResult)
	}
	lateOrder := lateResult["order_id"].(string)
	if _, e := db.Exec("UPDATE engine.orders SET expires_at=now()-interval '1 second' WHERE shop_id=$1 AND id=$2", shop, lateOrder); e != nil {
		t.Fatal(e)
	}
	t.Run("expiry_shop_scope", func(t *testing.T) {
		foreign := uuid()
		if _, err := db.Exec("INSERT INTO shops(id,name) VALUES($1,'unrelated')", foreign); err != nil {
			t.Fatal(err)
		}
		job := "expire-" + lateOrder
		enqueue := func(owner string) {
			if _, err := db.Exec(`INSERT INTO jobs(shop,id,kind,payload) VALUES($1,$2,'expire',jsonb_build_object('key',$3::text)) ON CONFLICT(shop,id) DO UPDATE SET due=now()`, owner, job, lateOrder); err != nil {
				t.Fatal(err)
			}
		}
		type snapshot struct {
			order, attempt, reservation string
			stock, events               int
		}
		read := func() snapshot {
			var v snapshot
			err := db.QueryRow(`SELECT o.status,a.status,r.status,v.stock_available,
      (SELECT count(*) FROM commerce_events WHERE shop_id=o.shop_id)
      FROM orders o JOIN payment_attempts a ON a.order_id=o.id AND a.shop_id=o.shop_id
      JOIN order_items i ON i.order_id=o.id AND i.shop_id=o.shop_id
      JOIN inventory_reservations r ON r.order_item_id=i.id AND r.shop_id=o.shop_id
      JOIN product_variants v ON v.id=r.variant_id AND v.shop_id=o.shop_id
      WHERE o.id=$1 AND o.shop_id=$2`, lateOrder, shop).Scan(&v.order, &v.attempt, &v.reservation, &v.stock, &v.events)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		before := read()
		if before.order != "pending" || before.reservation != "held" {
			t.Fatal(before)
		}
		enqueue(foreign)
		(&request{Server: s, Request: httptest.NewRequest("POST", "/", nil), shop: foreign}).process("expire", lateOrder)
		var tries int
		if err := db.QueryRow("SELECT tries FROM jobs WHERE shop=$1 AND id=$2", foreign, job).Scan(&tries); err != nil || tries != 1 || read() != before {
			t.Fatal("cross-shop expiry", err, tries, before, read())
		}
		run("expire", lateOrder)
		after := read()
		if after.order != "expired" || after.reservation != "released" || after.stock != before.stock+1 {
			t.Fatal("expiry", before, after)
		}
		enqueue(shop)
		run("expire", lateOrder)
		if read() != after {
			t.Fatal("duplicate release", after, read())
		}
	})
	if _, e := db.Exec("UPDATE product_variants SET stock_available=0 WHERE shop_id=$1 AND id=$2", shop, variant); e != nil {
		t.Fatal(e)
	}
	ok("payment-review", "", object{"attempt": lateResult["attempt_id"], "outcome": "success"})
	var disposition string
	if e := db.QueryRow("SELECT disposition FROM verified_charges WHERE shop_id=$1 AND attempt_id=$2", shop, lateResult["attempt_id"]).Scan(&disposition); e != nil || disposition != "stock_unavailable" {
		t.Fatal("late disposition", disposition, e)
	}
	ok("logout", sessions[win.i], object{})
	if code, _ := call("session", sessions[win.i], object{}); code != 401 {
		t.Fatal("logout")
	}
	if _, err = db.Exec("UPDATE engine.sessions SET expires=$2 WHERE shop=$1", shop, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if code, _ := checkout(lose.i); code != 401 {
		t.Fatal("expired session")
	}
}
func TestShopAuthorization(t *testing.T) {
	s, e := New(nil, Config{PublicURL: "http://localhost:8080", Shops: map[string]Shop{"a": {Key: strings.Repeat("a", 32)}}})
	if e != nil {
		t.Fatal(e)
	}
	req := httptest.NewRequest("POST", "/v1/products", nil)
	req.Header.Set("X-Shop-ID", "other")
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 32))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatal("cross-shop request")
	}
}

func TestSharedManagement(t *testing.T) {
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
	if e = db.QueryRow("select current_database()").Scan(&name); e != nil || name != "inshopa_engine_test" {
		t.Fatal("requires isolated test database")
	}
	if e = database.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	shop, key, other, otherKey := uuid(), id()+id(), uuid(), id()+id()
	if _, e = db.Exec("INSERT INTO shops(id,name) VALUES($1,'A'),($2,'B')", shop, other); e != nil {
		t.Fatal(e)
	}
	c := Config{PublicURL: "http://localhost:8080", Shops: map[string]Shop{shop: {Key: key, Cities: map[string][]string{"tehran": {"tehran"}}, Gateways: map[string]Gateway{"saman": {Sandbox: true}}}, other: {Key: otherKey}}}
	if url := os.Getenv("TEST_S3_ENDPOINT"); url != "" {
		c.Storage = Storage{Endpoint: url, Region: "us-east-1", Bucket: os.Getenv("TEST_S3_BUCKET"), AccessKey: os.Getenv("TEST_S3_ACCESS_KEY"), SecretKey: os.Getenv("TEST_S3_SECRET_KEY")}
	}
	s, e := New(db, c)
	if e != nil {
		t.Fatal(e)
	}
	h := s.Handler()
	for _, tc := range []struct{ key, header string }{{otherKey, shop}, {key, other}} {
		req := httptest.NewRequest("GET", "/v1/shops/"+shop+"/products", nil)
		req.Header.Set("Authorization", "Bearer "+tc.key)
		req.Header.Set("X-Shop-ID", tc.header)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatal("foreign access", rec.Code)
		}
	}
	if s.storage != nil {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("search_path", "engine,pg_catalog")
		u.RawQuery = q.Encode()
		t.Run("lost_commit", func(t *testing.T) {
			contracttest.ImageCommit(t, h, &s.DB, u.String(), shop, map[string]string{"Authorization": "Bearer " + key}, func() error { return s.cleanupImages(t.Context()) })
		})
	}
	contracttest.Seller(t, h, shop, map[string]string{"Authorization": "Bearer " + key}, contracttest.Preconfigured, s.storage != nil, s.DB)
	if err := s.cleanupImages(t.Context()); err != nil {
		t.Fatal(err)
	}
}
