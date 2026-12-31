// Package contracttest runs the same HTTP cases through either host's real middleware.
package contracttest

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type obj = map[string]any

func Seller(t *testing.T, h http.Handler, shop string, auth map[string]string, storage bool) {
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
	for _, route := range []string{"GET /products", "POST /products/bulk-create", "POST /products/bulk-edit", "POST /products", "GET /products/:id", "PATCH /products/:id", "DELETE /products/:id", "GET /products/:id/options", "PATCH /products/:id/options", "GET /products/:id/variants", "POST /products/:id/variants", "GET /products/:id/variants/:id", "PATCH /products/:id/variants/:id", "DELETE /products/:id/variants/:id", "PATCH /products/:id/images/:id", "POST /products/:id/convert-to-simple", "POST /products/:id/image-uploads", "POST /products/:id/images", "DELETE /products/:id/images/:id", "GET /products/:id/stock-alerts", "PUT /products/:id/variants/:id/stock-alert", "GET /orders", "GET /orders/:id", "PATCH /orders/:id/fulfillment", "GET /refund-requests", "PATCH /refund-requests/:id", "GET /shipping", "PATCH /shipping", "GET /gateway-versions", "POST /gateway-versions", "PATCH /payment-methods/saman"} {
		method, path, _ := strings.Cut(route, " ")
		path = root + strings.ReplaceAll(path, ":id", "55555555-5555-4555-8555-555555555555")
		if n, _ := invoke(method, path, nil, nil); n != 401 && n != 403 {
			t.Fatalf("unprotected or missing %s: %d", route, n)
		}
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
	run("GET", "/refund-requests", nil, 200)
	run("GET", "/gateway-versions", nil, 200)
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
		if status, out := invoke("PUT", u["upload_url"].(string), img.Bytes(), hdr); status != 200 {
			t.Fatal("image upload", status, out)
		}
		im := run("POST", p+"/images", obj{"upload_id": u["upload_id"]}, 201)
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
