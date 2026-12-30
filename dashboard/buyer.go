package dashboard

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"inshopa.ir/engine/storefront"
)

const BuyerVersion = "storefront-v1"

func (m Manifest) SupportsBuyer() bool {
	return m.BuyerVersion == BuyerVersion && m.BuyerReturns && m.BuyerMedia == m.Images &&
		(m.BuyerAuth == "managed" || m.BuyerAuth == "built-in" || m.BuyerAuth == "custom" && len(m.BuyerProvider) == 43)
}

//go:embed storefront.openapi.json
var BuyerExtensions string

var buyerRoutes []route

func init() {
	var spec struct {
		Paths map[string]map[string]json.RawMessage
	}
	for _, doc := range []string{storefront.OpenAPI, BuyerExtensions} {
		if err := json.Unmarshal([]byte(doc), &spec); err != nil {
			panic(err)
		}
	}
	add := func(method, path, op string) {
		parts := strings.Split(path, "/")
		for i, p := range parts {
			if strings.HasPrefix(p, "{") {
				parts[i] = "[a-zA-Z0-9_-]{1,100}"
			} else {
				parts[i] = regexp.QuoteMeta(p)
			}
		}
		buyerRoutes = append(buyerRoutes, route{method, op, regexp.MustCompile("^" + strings.Join(parts, "/") + "$")})
	}
	for path, methods := range spec.Paths {
		for verb, raw := range methods {
			if verb == "parameters" {
				continue
			}
			var entry struct{ OperationID string }
			if json.Unmarshal(raw, &entry) != nil || entry.OperationID == "" {
				panic(path)
			}
			add(strings.ToUpper(verb), strings.TrimPrefix(path, "/v1"), entry.OperationID)
		}
	}

}
func BuyerOperation(method, target string) string {
	if len(target) > 4096 || strings.ContainsAny(target, "#\r\n\\") {
		return ""
	}
	path, query, _ := strings.Cut(target, "?")
	vals, err := url.ParseQuery(query)
	if err != nil {
		return ""
	}
	for _, v := range vals {
		if len(v) != 1 {
			return ""
		}
	}
	for _, r := range buyerRoutes {
		if r.method == method && r.pattern.MatchString(path) {
			return r.op
		}
	}
	return ""
}
func BuyerAuthAllowed(mode, op string) bool {
	if !strings.HasPrefix(op, "auth/") || op == "auth/logout" {
		return true
	}
	switch op {
	case "auth/exchange":
		return mode == "managed"
	case "auth/custom", "auth/custom-return":
		return mode == "custom"
	default:
		return mode == "built-in"
	}
}
func PaymentOperation(op string) bool { return op == "checkoutBuyerCart" || op == "retryOrderPayment" }
