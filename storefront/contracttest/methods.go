package contracttest

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type MethodFixture struct {
	DB                            *sql.DB
	Shop, Variant, Province, City string
	Fee                           int
	Send                          func(method, path, key string, body object, status int) object
	Enable                        func(method string, on bool)
	Install                       func(http.RoundTripper)
}
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Methods uses real checkout, retry and storefront requests with a simulated
// provider. It needs three available units in a new shop with SnappPay and PayPing.
func Methods(t *testing.T, f MethodFixture) {
	t.Helper()
	send := f.Send
	cart := "/v1/me/carts/" + f.Shop
	dest := object{"destination": object{"full_name": "Test Buyer", "province_id": f.Province, "city_id": f.City, "postal_code": "1234567890", "address": "A valid street address"}}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.DB.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	checkMethods := func(raw any, want ...string) {
		t.Helper()
		got := raw.([]any)
		if len(got) != len(want) {
			t.Fatal(got, want)
		}
		for _, m := range want {
			if !slices.Contains(got, any(m)) {
				t.Fatal(got, want)
			}
		}
	}
	for i, total := range []int{110000, 110000, 110001} {
		many := i > 0
		f.Enable("payping", many)
		exec("UPDATE product_variants SET price_irr=$2 WHERE id=$1", f.Variant, total-f.Fee)
		state := "yes"
		offers, starts := 0, 0
		f.Install(roundTrip(func(r *http.Request) (*http.Response, error) {
			reply := func(body string) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
			switch r.URL.Path {
			case "/api/online/v1/oauth/token":
				return reply(`{"access_token":"test"}`)
			case "/api/online/offer/v1/eligible":
				offers++
				if r.URL.Query().Get("amount") != fmt.Sprint(total) {
					t.Fatal("offer amount", r.URL)
				}
				if state == "error" {
					return nil, errors.New("offline")
				}
				return reply(fmt.Sprintf(`{"successful":true,"response":{"eligible":%t,"title_message":"title","description":"desc"}}`, state == "yes"))
			case "/api/online/payment/v1/token":
				starts++
				var purchase struct {
					Amount int `json:"amount"`
				}
				if json.NewDecoder(r.Body).Decode(&purchase) != nil || purchase.Amount != total {
					t.Fatal("purchase amount", purchase.Amount)
				}
				if starts == 1 {
					return reply(`{"successful":false}`)
				}
				return reply(fmt.Sprintf(`{"successful":true,"response":{"paymentToken":"test-%s-%d","paymentPageUrl":"https://api.snapppay.ir/pay/session-1"}}`, f.Shop, i))
			}
			t.Fatal("unexpected provider request", r.URL.Path)
			return nil, errors.New("unexpected")
		}))
		verify := func(o object) {
			t.Helper()
			v, ok := o["snapppay_offer"].(object)
			if state == "yes" {
				if !ok || v["eligible"] != true || v["title_message"] != "title" || v["description"] != "desc" {
					t.Fatal("missing offer", v)
				}
			} else if o["snapppay_offer"] != nil {
				t.Fatal("invalid offer", v)
			}
		}
		names := []string{"snapppay"}
		if many {
			names = append(names, "payping")
		}
		checkMethods(send("GET", "/v1/storefront", "", nil, 200)["payment_methods"], names...)
		send("PUT", cart+"/items/"+f.Variant, "", object{"quantity": 1}, 200)
		var q object
		for _, state = range []string{"no", "error", "yes"} {
			q = send("POST", cart+"/shipping-quotes", "", dest, 201)["quote"].(object)
			verify(q)
		}
		key := fmt.Sprintf("shared-method-%d", i)
		payload := object{"quote_id": q["id"]}
		buy := func(suffix string, status int) object {
			return send("POST", cart+"/checkout", key+suffix, payload, status)
		}
		reject := func(v object, code string) {
			t.Helper()
			if v["error"].(object)["code"] != code {
				t.Fatal(v, code)
			}
		}
		if !many {
			f.Enable("snapppay", false)
			reject(buy("-zero", 409), "GATEWAY_NOT_READY")
			f.Enable("snapppay", true)
			payload["payment_method"] = "payping"
			reject(buy("-off", 409), "GATEWAY_NOT_READY")
		} else {
			reject(buy("-missing", 422), "PAYMENT_METHOD_REQUIRED")
			if total%10 != 0 {
				payload["payment_method"] = "payping"
				reject(buy("-amount", 422), "PAYMENT_AMOUNT_UNSUPPORTED")
			}
		}
		payload["payment_method"] = "bale"
		reject(buy("-absent", 409), "GATEWAY_NOT_READY")
		delete(payload, "payment_method")
		if many {
			payload["payment_method"] = "snapppay"
		}
		exec("UPDATE checkout_quotes SET expires_at=now() WHERE id=$1", q["id"])
		changed := buy("-expired", 409)
		reject(changed, "CHECKOUT_CHANGED")
		q = changed["error"].(object)["details"].(object)["quote"].(object)
		verify(q)
		payload["quote_id"] = q["id"]
		// Three quote offers and one replacement. Each financial start must add
		// exactly one independent eligibility call, even when its API request is replayed.
		if starts != 0 || offers != 4 {
			t.Fatal("preview calls", starts, offers)
		}
		first := buy("-first", 200)
		if first["payment_status"] != "failed" || first["provider_mode"] != "snapppay" || buy("-first", 200)["attempt_id"] != first["attempt_id"] || starts != 1 || offers != 5 {
			t.Fatal("initial", first, starts, offers)
		}
		order := "/v1/me/orders/" + first["order_id"].(string)
		for _, state = range []string{"no", "error", "yes"} {
			detail := send("GET", order, "", nil, 200)
			verify(detail)
			var retry []string
			if state == "yes" {
				retry = append(retry, "snapppay")
			}
			if many && total%10 == 0 {
				retry = append(retry, "payping")
			}
			checkMethods(detail["retry_methods"], retry...)
		}
		retry := func() object {
			return send("POST", order+"/payment-attempts", key+"-retry", object{"payment_method": "snapppay"}, 200)
		}
		second := retry()
		if second["payment_status"] != "pending" || second["provider_mode"] != "snapppay" || second["payment_url"] != "https://api.snapppay.ir/pay/session-1" || second["attempt_id"] == first["attempt_id"] || retry()["attempt_id"] != second["attempt_id"] || starts != 2 || offers != 9 {
			t.Fatal("retry", second, starts, offers)
		}
	}
}
