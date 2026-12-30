// Package contracttest runs identical buyer journeys against both hosts.
package contracttest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type Fixture struct {
	Handler                                                 http.Handler
	Headers                                                 map[string]string
	CatalogHost, Buyer, Other, Shop, Method, Province, City string
}

type object = map[string]any

// Buyer expects two published products, two verified buyers and a local test gateway.
func Buyer(t *testing.T, f Fixture) {
	t.Helper()
	send := func(method, path, token, key string, body object, status int) object {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/v1"+path, bytes.NewReader(raw))
		for k, v := range f.Headers {
			req.Header.Set(k, v)
		}
		if f.CatalogHost != "" && token == "" {
			req.Header.Set("X-Storefront-Host", f.CatalogHost)
		}
		if token != "" {
			req.Header.Set("X-Session-Token", token)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		f.Handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: got %d, want %d", method, path, rec.Code, status)
		}
		var result object
		if e := json.Unmarshal(rec.Body.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		return result
	}
	if send("GET", "/storefront", "", "", nil, 200)["id"] != f.Shop {
		t.Fatal("wrong storefront")
	}
	list := send("GET", "/storefront/products?limit=2&in_stock=true", "", "", nil, 200)
	products := list["products"].([]any)
	if len(products) != 2 || list["limit"] != float64(2) {
		t.Fatal("unexpected listing")
	}
	cart := "/me/carts/" + f.Shop
	variants := []string{}
	for _, p := range products {
		id := p.(object)["id"].(string)
		detail := send("GET", "/storefront/products/"+id, "", "", nil, 200)
		variant := detail["variants"].([]any)[0].(object)
		if variant["stock_available"] == nil || detail["images"] == nil || detail["options"] == nil {
			t.Fatal("incomplete product")
		}
		v := variant["id"].(string)
		variants = append(variants, v)
		send("PUT", cart+"/items/"+v, f.Buyer, "", object{"quantity": 1}, 200)
	}
	changed := send("PUT", cart+"/items/"+variants[0], f.Buyer, "", object{"quantity": 2}, 200)
	items := changed["items"].([]any)
	counts := map[string]float64{}
	for _, item := range items {
		v := item.(object)
		counts[v["variant_id"].(string)] = v["quantity"].(float64)
	}
	if len(items) != 2 || counts[variants[0]] != 2 || counts[variants[1]] != 1 {
		t.Fatal("single item mutation changed siblings")
	}
	if len(send("GET", cart, f.Other, "", nil, 200)["items"].([]any)) != 0 {
		t.Fatal("cross-buyer cart")
	}
	if len(send("DELETE", cart+"/items/"+variants[1], f.Buyer, "", nil, 200)["items"].([]any)) != 1 {
		t.Fatal("delete changed sibling")
	}
	dest := object{"full_name": "Test buyer", "province_id": f.Province, "city_id": f.City, "address": "Tehran, Test Street, Number 1", "postal_code": "0123456789"}
	q := send("POST", cart+"/shipping-quotes", f.Buyer, "", object{"destination": dest}, 201)["quote"].(object)
	purchase := object{"quote_id": q["id"]}
	if f.Method != "" {
		purchase["payment_method"] = f.Method
	}
	buy := func() object { return send("POST", cart+"/checkout", f.Buyer, "shared-purchase", purchase, 200) }
	first, second := buy(), buy()
	if first["order_id"] != second["order_id"] || first["attempt_id"] != second["attempt_id"] || first["payment_status"] == nil {
		t.Fatal("checkout replay")
	}
	path := "/me/orders/" + first["order_id"].(string)
	for _, tc := range []struct {
		token string
		n     int
	}{{f.Buyer, 1}, {f.Other, 0}} {
		if len(send("GET", "/me/orders", tc.token, "", nil, 200)["orders"].([]any)) != tc.n {
			t.Fatal("unexpected orders")
		}
	}
	send("GET", path, f.Other, "", nil, 404)
	send("POST", path+"/cancellation", f.Other, "", nil, 404)
	send("GET", path+"/refund-requests", f.Other, "", nil, 404)
	send("GET", path, f.Buyer, "", nil, 200)
	send("POST", path+"/payment-refresh", f.Buyer, "", nil, 200)
	if send("POST", path+"/cancellation", f.Buyer, "", nil, 200)["status"] != "cancelled" {
		t.Fatal("not cancelled")
	}
}
