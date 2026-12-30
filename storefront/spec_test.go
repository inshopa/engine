package storefront

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"inshopa.ir/engine/core/orders"
)

func TestContract(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(OpenAPI), &doc); err != nil {
		t.Fatal(err)
	}
	var check func(any)
	check = func(v any) {
		switch n := v.(type) {
		case []any:
			for _, item := range n {
				check(item)
			}
		case map[string]any:
			if ref, ok := n["$ref"].(string); ok {
				var at any = doc
				for _, key := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
					object, _ := at.(map[string]any)
					at = object[key]
					if at == nil {
						t.Fatalf("unresolved reference %s", ref)
					}
				}
			}
			for _, item := range n {
				check(item)
			}
		}
	}
	check(doc)
	mux := http.NewServeMux()
	API[Tx, orders.Reader]{}.Register(mux, http.NotFound, http.NotFound)
	param := regexp.MustCompile(`\{[^}]+\}`)
	seen := map[string]bool{}
	for path, entry := range doc["paths"].(map[string]any) {
		for method, op := range entry.(map[string]any) {
			if method == "parameters" {
				continue
			}
			name, _ := op.(map[string]any)["operationId"].(string)
			if name == "" || seen[name] {
				t.Fatalf("invalid operationId at %s %s", method, path)
			}
			seen[name] = true
			req := httptest.NewRequest(strings.ToUpper(method), param.ReplaceAllString(path, "id"), nil)
			_, pattern := mux.Handler(req)
			if pattern != req.Method+" "+path && !(req.Method == "HEAD" && pattern == "GET "+path) {
				t.Errorf("%s %s matched %q", req.Method, path, pattern)
			}
		}
	}
	if len(seen) != 21 {
		t.Fatalf("got %d storefront operations", len(seen))
	}
}
