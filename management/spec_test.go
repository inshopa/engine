package management

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"

	"inshopa.ir/engine/core/orders"
	"strings"
	"testing"
)

func TestContract(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(OpenAPI), &doc); err != nil {
		t.Fatal(err)
	}
	var check func(any)
	check = func(v any) {
		switch m := v.(type) {
		case []any:
			for _, it := range m {
				check(it)
			}
		case map[string]any:
			if raw, ok := m["$ref"].(string); ok {
				var at any = doc
				for _, part := range strings.Split(strings.TrimPrefix(raw, "#/"), "/") {
					at = at.(map[string]any)[part]
					if at == nil {
						t.Fatal("missing", raw)
					}
				}
			}
			for _, it := range m {
				check(it)
			}
		}
	}
	check(doc)
	mux := http.NewServeMux()
	Catalog[any, CatalogWriter]{}.Register(mux)
	Panel[any, SellerTx, GatewayInput, orders.Reader]{}.Register(mux)
	parameter := regexp.MustCompile(`\{\w+\}`)
	count := 0
	for path, raw := range doc["paths"].(map[string]any) {
		if !strings.HasPrefix(path, "/v1/shops/{shopId}/") {
			t.Fatal(path)
		}
		for method, op := range raw.(map[string]any) {
			if method == "parameters" {
				continue
			}
			if op.(map[string]any)["operationId"] == nil {
				t.Fatal(method, path)
			}
			verb := strings.ToUpper(method)
			req := httptest.NewRequest(verb, parameter.ReplaceAllString(path, "sample"), nil)
			if _, pattern := mux.Handler(req); pattern != verb+" "+path {
				t.Errorf("%s %s matched %q", verb, path, pattern)
			}
			count++
		}
	}
	if count != 31 {
		t.Fatal("expected 31 seller operations", count)
	}
}
