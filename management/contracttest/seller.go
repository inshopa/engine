// Package contracttest runs the same HTTP cases through either host's real middleware.
package contracttest

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"image"
	"image/png"
	"inshopa.ir/engine/management"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

type obj = map[string]any

type GatewaySetup int

const (
	Preconfigured GatewaySetup = iota
	SellerCredentials
)

func Seller(t *testing.T, h http.Handler, shop string, auth map[string]string, setup GatewaySetup, storage bool, db *sql.DB) {
	t.Helper()
	root := "/v1/shops/" + shop
	invoke := func(method, path string, body any, headers map[string]string) (int, obj) {
		var buf bytes.Buffer
		if raw, ok := body.([]byte); ok {
			buf.Write(raw)
		} else if body != nil {
			json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Idempotency-Key", "test-key-001")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var out obj
		if w.Code == 204 && w.Body.Len() != 0 {
			t.Fatal("unexpected body on 204")
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	run := func(method, path string, body any, want int) obj {
		t.Helper()
		got, out := invoke(method, root+path, body, auth)
		if got != want {
			t.Fatalf("%s %s: got %d expected %d: %v", method, path, got, want, out)
		}
		return out
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal([]byte(management.OpenAPI), &spec); err != nil {
		t.Fatal(err)
	}
	parameter := regexp.MustCompile(`\{\w+\}`)
	count := 0
	for template, verbs := range spec.Paths {
		path := strings.Replace(template, "{shopId}", shop, 1)
		path = strings.Replace(path, "{provider}", "saman", 1)
		path = parameter.ReplaceAllString(path, "55555555-5555-4555-8555-555555555555")
		for verb := range verbs {
			if verb == "parameters" {
				continue
			}
			count++
			if n, _ := invoke(strings.ToUpper(verb), path, nil, nil); n != 401 && n != 403 {
				t.Fatalf("unprotected or missing %s %s: %d", verb, path, n)
			}
		}
	}
	if count != 31 {
		t.Fatal("unexpected operation count", count)
	}
	run("GET", "/products?status=wrong", nil, 422)
	run("POST", "/products/bulk-create", obj{"products": []obj{{"title": "Second", "price_irr": 12000, "stock_available": 2}}}, 201)
	item := run("POST", "/products", obj{"title": "Test", "price_irr": 10000, "stock_available": 3, "status": "draft"}, 201)
	pid := item["product"].(obj)["id"].(string)
	vid := item["default_variant"].(obj)["id"].(string)
	p := "/products/" + pid
	v := p + "/variants/" + vid
	run("GET", p, nil, 200)
	run("GET", p+"/variants", nil, 200)
	run("GET", p+"/options", nil, 200)
	run("GET", "/products?limit=1&offset=0&status=draft", nil, 200)
	patch := obj{"title": "Updated", "expected": obj{"title": "Test"}}
	run("PATCH", p, patch, 200)
	run("PATCH", p, patch, 409)
	variant := run("GET", v, nil, 200)["variant"].(obj)
	updated := run("PATCH", v, obj{"price_irr": 12000, "expected_updated_at": variant["updated_at"]}, 200)
	run("POST", "/products/bulk-edit", obj{"variants": []obj{{"id": vid, "product_id": pid, "expected_updated_at": updated["updated_at"], "price_irr": 15000}}}, 200)
	run("PUT", v+"/stock-alert", obj{"enabled": true, "threshold": 4}, 200)
	run("GET", p+"/stock-alerts", nil, 200)
	for _, path := range []string{"/orders", "/orders?limit=99999999999999999999999&offset=-1"} {
		if _, ok := run("GET", path, nil, 200)["orders"].([]any); !ok {
			t.Fatal("orders must be an array")
		}
	}
	refunds := run("GET", "/refund-requests", nil, 200)
	if _, ok := refunds["items"].([]any); !ok || refunds["next_offset"] != float64(0) {
		t.Fatal("invalid refund page", refunds)
	}
	run("GET", "/refund-requests?limit=101", nil, 400)
	run("PATCH", "/payment-methods/saman", obj{}, 422)
	run("PATCH", "/shipping", obj{}, 422)
	run("PATCH", "/orders/55555555-5555-4555-8555-555555555555/fulfillment", obj{}, 400)
	run("PATCH", p+"/images/55555555-5555-4555-8555-555555555555", obj{}, 422)
	body := obj{"provider": "saman", "test_mode": true, "merchant_code": "local-test-terminal"}
	if setup == Preconfigured {
		run("POST", "/gateway-versions", body, 400)
		delete(body, "merchant_code")
	}
	created := run("POST", "/gateway-versions", body, 201)
	if created["credentials"] != "********" || created["provider"] != "saman" {
		t.Fatal("gateway not masked")
	}
	versions := run("GET", "/gateway-versions", nil, 200)["gateway_versions"].([]any)
	if len(versions) == 0 {
		t.Fatal("missing gateway")
	}
	for _, row := range versions {
		if row.(obj)["credentials"] != "********" {
			t.Fatal("credential leak")
		}
	}
	toggle := run("PATCH", "/payment-methods/saman", obj{"enabled": false}, 200)
	if toggle["enabled"] != false || toggle["provider"] != "saman" {
		t.Fatal("wrong toggle")
	}

	state := run("GET", "/shipping", nil, 200)
	in := obj{"expected": state, "origin_province": "tehran", "origin_city": "tehran", "coverage": "iran", "local_fee_irr": 10000, "other_fee_irr": 20000}
	run("PATCH", "/shipping", in, 200)
	run("PATCH", "/shipping", in, 409)
	if storage {
		u := run("POST", p+"/image-uploads", nil, 201)
		var img bytes.Buffer
		if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
			t.Fatal(err)
		}
		hdr := map[string]string{"Content-Type": "image/png", "X-Upload-Token": u["headers"].(obj)["X-Upload-Token"].(string)}
		if auth["X-Session-Token"] != "" {
			for k, v := range auth {
				hdr[k] = v
			}
		}
		expired := run("POST", p+"/image-uploads", nil, 201)
		if _, err := db.Exec("UPDATE media_uploads SET expires_at=now()-interval '1 second' WHERE id=$1", expired["upload_id"]); err != nil {
			t.Fatal(err)
		}
		hdr["X-Upload-Token"] = expired["headers"].(obj)["X-Upload-Token"].(string)
		if code, _ := invoke("PUT", expired["upload_url"].(string), img.Bytes(), hdr); code != 401 && code != 403 {
			t.Fatal("expired PUT", code)
		}
		hdr["X-Upload-Token"] = u["headers"].(obj)["X-Upload-Token"].(string)
		type result struct {
			code int
			out  obj
		}
		results := make(chan result, 2)
		for range 2 {
			go func() {
				code, data := invoke("PUT", u["upload_url"].(string), img.Bytes(), hdr)
				results <- result{code, data}
			}()
		}
		win, lose := <-results, <-results
		if win.code != 200 {
			win, lose = lose, win
		}
		if lose.code != 401 && lose.code != 403 && lose.code != 409 {
			t.Fatal("concurrent upload", win.code, lose.code)
		}
		if status, out := win.code, win.out; status != 200 || out["status"] != "uploaded" || out["upload_id"] != u["upload_id"] || out["width"] != float64(4) || out["height"] != float64(4) {
			t.Fatal("image upload", status, out)
		}
		if status, _ := invoke("PUT", u["upload_url"].(string), img.Bytes(), hdr); status != 403 && status != 401 {
			t.Fatal("reused upload token", status)
		}
		im := run("POST", p+"/images", obj{"upload_id": u["upload_id"]}, 201)
		if again := run("POST", p+"/images", obj{"upload_id": u["upload_id"]}, 201); again["id"] != im["id"] || again["size_bytes"] != im["size_bytes"] {
			t.Fatal("attach replay changed object")
		}
		var committed bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM media_uploads u JOIN media_objects m ON (m.shop_id,m.id)=(u.shop_id,u.media_object_id) WHERE u.id=$1 AND u.status='attached' AND m.size_bytes=$2)", u["upload_id"], im["size_bytes"]).Scan(&committed); err != nil || !committed {
			t.Fatal("missing committed image", err)
		}
		t.Log("storage: expiry, concurrent PUT, rejected reuse and attachment replay passed")
		ip := p + "/images/" + im["id"].(string)
		run("PATCH", ip, obj{"expected": "", "alt_text": "Test"}, 204)
		run("PATCH", ip, obj{"cover": true}, 204)
		run("DELETE", ip, nil, 200)
	} else {
		run("POST", p+"/image-uploads", nil, 503)
	}
	opt := run("PATCH", p+"/options", obj{"options": []obj{{"label": "Color", "values": []obj{{"label": "Black"}, {"label": "White"}}}}}, 200)["options"].([]any)[0].(obj)
	var ids []string
	for _, value := range opt["values"].([]any) {
		v := run("POST", p+"/variants", obj{"price_irr": 21000, "stock_available": 3, "options": obj{opt["id"].(string): value.(obj)["id"]}}, 201)
		ids = append(ids, v["id"].(string))
	}
	run("DELETE", p+"/variants/"+ids[0], nil, 200)
	run("POST", p+"/convert-to-simple", obj{"price_irr": 21000, "stock_available": 3}, 200)
	run("DELETE", p, nil, 200)
}
