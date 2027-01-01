package host

import (
	"encoding/json"
	"inshopa.ir/engine/internal/database"
	"inshopa.ir/engine/providers/reconcile/contracttest"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestGatewayModes(t *testing.T) {
	dsn := os.Getenv("ENGINE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated database")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err = db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "inshopa_engine_test" {
		t.Fatal("requires isolated database")
	}
	if err = database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	contracttest.GatewayModes(t, func(t *testing.T, p string, test bool) (string, string) {
		shop, key := uuid(), id()+id()
		if _, err := db.Exec("INSERT INTO shops(id,name) VALUES($1,'test')", shop); err != nil {
			t.Fatal(err)
		}
		g := recoveryGateway(t, p)
		g.Sandbox = test
		if p == "zibal" && test {
			g.Merchant = "zibal"
		}
		if p == "snapppay" && test {
			g.BaseURL = "https://stage.example"
		}
		server, err := New(db, Config{PublicURL: "https://shop.example", Shops: map[string]Shop{shop: {Key: key, Gateways: map[string]Gateway{p: g}}}})
		if err != nil {
			var n int
			if !strings.Contains(err.Error(), "gateway settings") || db.QueryRow("SELECT count(*) FROM gateway_settings WHERE shop_id=shop_uuid($1)", shop).Scan(&n) != nil || n != 0 {
				t.Fatal("unexpected configuration result", err, n)
			}
			return "", ""
		}
		var initial string
		if err := db.QueryRow("SELECT mode FROM gateway_settings WHERE shop_id=shop_uuid($1) AND current", shop).Scan(&initial); err != nil || initial != g.mode(p) {
			t.Fatal("bootstrap mode", initial, err)
		}
		data, _ := json.Marshal(object{"provider": p, "test_mode": test, "seller_responsibility_confirmed": !test})
		path := "/v1/shops/" + shop + "/gateway-versions"
		send := func(method, body string, want int) object {
			req := httptest.NewRequest(method, path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("X-Shop-ID", shop)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			server.Handler().ServeHTTP(w, req)
			var result object
			if w.Code != want || json.Unmarshal(w.Body.Bytes(), &result) != nil || strings.Contains(w.Body.String(), key) {
				t.Fatal("gateway API", method, w.Code)
			}
			return result
		}
		if !test {
			unconfirmed, _ := json.Marshal(object{"provider": p})
			send("POST", string(unconfirmed), 422)
		}
		out := send("POST", string(data), 201)
		var stored string
		if err := db.QueryRow("SELECT mode FROM gateway_settings WHERE shop_id=shop_uuid($1) AND id=$2 AND current", shop, out["id"]).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		list := send("GET", "", 200)
		if list["capabilities"].(object)["local_gateway_testing"] != test || out["credentials"] != "********" || out["local_test_only"] != test {
			t.Fatal("capability or masking")
		}
		if stored != initial {
			t.Fatal("version changed mode")
		}
		return out["provider_mode"].(string), stored
	})
}

func TestStageRecovery(t *testing.T) {
	g := recoveryGateway(t, "snapppay")
	g.Sandbox = true
	g.BaseURL = "https://fixture-stage.snapppay.ir"
	p := &providerProbe{t: t, name: "snapppay", stage: true}
	testCheckout(t, checkoutCase{provider: p.name, gateway: g, run: p.exercise})
}

func TestGatewayBoundaries(t *testing.T) {
	for _, name := range []string{"zibal", "payping", "digipay", "snapppay", "bale", "parsian", "saman", "mock", "custom_sandbox", "snapppay_stage"} {
		if (Gateway{Endpoint: "https://shop.example", Secret: id() + id()}).valid(name) {
			t.Fatal(name)
		}
	}
	for _, g := range []Gateway{{Merchant: "zibal"}, {Merchant: "live", Sandbox: true}, {Merchant: "not valid"}} {
		if g.valid("zibal") {
			t.Fatal("merchant mismatch")
		}
	}
	for _, test := range []bool{false, true} {
		g := Gateway{Endpoint: "https://shop.example", Secret: id() + id(), Sandbox: test}
		if !g.valid("partner") || g.mode("partner") != map[bool]string{true: "custom_sandbox", false: "custom"}[test] {
			t.Fatal("custom")
		}
	}
}
