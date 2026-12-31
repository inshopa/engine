package host

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	for _, tc := range []struct {
		raw              string
		products, images int
		storage          int64
	}{
		{`{}`, 500, 10, 0}, {`{"products":null}`, 0, 10, 0}, {`{"products":12,"imagesPerProduct":3,"storageBytes":512}`, 12, 3, 512},
	} {
		var l Limits
		if e := json.Unmarshal([]byte(tc.raw), &l); e != nil {
			t.Fatal(e)
		}
		s, e := New(nil, Config{PublicURL: "http://localhost:8080", Shops: map[string]Shop{"shop": {Key: strings.Repeat("x", 40), Limits: l}}})
		if e != nil {
			t.Fatal(e)
		}
		v := s.Config.Shops["shop"].Limits
		if v.Products != tc.products || v.Images != tc.images || v.Storage != tc.storage {
			t.Fatal(v)
		}
	}
	for _, raw := range []string{`{"products":0}`, `{"products":-1}`, `{"image":1}`} {
		var l Limits
		if json.Unmarshal([]byte(raw), &l) == nil {
			t.Fatal(raw)
		}
	}
	for _, tc := range []struct {
		g    Gateway
		mode string
	}{
		{Gateway{Endpoint: "https://shop.example"}, "custom"}, {Gateway{Endpoint: "https://shop.example", Sandbox: true}, "custom_sandbox"},
	} {
		if tc.g.mode("acme") != tc.mode {
			t.Fatal(tc.mode)
		}
	}
}
