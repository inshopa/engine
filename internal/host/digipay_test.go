package host

import (
	"encoding/json"
	"inshopa.ir/engine/providers/digipay"
	"inshopa.ir/engine/storefront/contracttest"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type paymentTransport func(*http.Request) (*http.Response, error)

func (f paymentTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
func testDigiGateway() Gateway {
	return Gateway{Digi: digipay.Credentials{ClientID: "test", ClientSecret: "private", Username: "test", Password: "test"}}
}

func testDigi(t *testing.T, s *Server, shop, key string, checkout func() (int, object)) {
	const tracking = "123456789"
	var aid, oid string
	starts, verifies, deliveries := 0, 0, 0
	var first string
	rejected := 0
	s.paymentTransport = paymentTransport(func(req *http.Request) (*http.Response, error) {
		response := `{"result":{"status":0}}`
		switch req.URL.Path {
		case "/digipay/api/oauth/token":
			response = `{"access_token":"token"}`
		case "/digipay/api/tickets/business":
			starts++
			var in struct {
				ProviderID       string
				BasketDetailsDto struct{ Items []digipay.Item }
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				t.Fatal(err)
			}
			aid = in.ProviderID
			var variant string
			if err := s.DB.QueryRow("SELECT i.variant_id FROM order_items i JOIN payment_attempts a ON a.order_id=i.order_id WHERE a.id=$1", aid).Scan(&variant); err != nil {
				t.Fatal(err)
			}
			if len(in.BasketDetailsDto.Items) != 1 || in.BasketDetailsDto.Items[0] != (digipay.Item{ProductCode: variant, Brand: "Original", ProductType: 2, Count: 1}) {
				t.Fatal(in.BasketDetailsDto)
			}
			early := url.Values{"type": {"13"}, "result": {"SUCCESS"}, "providerId": {aid}, "amount": {"10100"}, "trackingCode": {tracking}}
			for _, candidate := range []string{"987654321", tracking, tracking} {
				early.Set("trackingCode", candidate)
				r := httptest.NewRequest("POST", "/return/"+shop+"/"+aid, strings.NewReader(early.Encode()))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, r)
				if w.Code != 200 || verifies != 0 {
					t.Fatal("early callback", w.Code, verifies)
				}
			}
			response = `{"result":{"status":0},"ticket":"v2:example","redirectUrl":"https://www.mydigipay.com/web-pay/tgs/v2:example"}`
		case "/digipay/api/purchases/verify":
			var body map[string]string
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["trackingCode"] == "987654321" {
				rejected++
				return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
			verifies++
			if verifies == 1 {
				return nil, io.ErrUnexpectedEOF
			}
			response = `{"result":{"status":0},"providerId":"` + aid + `","trackingCode":"123456789","amount":10100,"paymentGateway":10}`
		case "/digipay/api/purchases/deliver":
			deliveries++
			b, _ := io.ReadAll(req.Body)
			var v struct {
				TrackingCode, InvoiceNumber string
				DeliveryDate                int64
				Products                    []string
			}
			if json.Unmarshal(b, &v) != nil || v.TrackingCode != tracking || v.InvoiceNumber != oid || v.DeliveryDate <= 0 || len(v.Products) != 1 {
				t.Fatal("delivery body", string(b))
			}
			if deliveries == 1 {
				first = string(b)
				return nil, io.ErrUnexpectedEOF
			}
			if first != string(b) {
				t.Fatal("delivery changed after retry")
			}
		default:
			t.Fatal(req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response)), Header: http.Header{}}, nil
	})
	status, out := checkout()
	if status != 200 || starts != 1 {
		t.Fatal(status, out, starts)
	}
	aid = out["attempt_id"].(string)
	oid = out["order_id"].(string)
	contracttest.CallbackBoundary(t, s.DB, aid, "digipay", directReturn(s, shop, aid), func() contracttest.Calls {
		return contracttest.Calls{Start: starts, Verify: verifies, Rejected: rejected}
	})
	check := func(expected string) {
		var ticket, code string
		if err := s.DB.QueryRow("SELECT coalesce(digipay_ticket,''),coalesce(provider_reference,'') FROM payment_attempts WHERE id=$1", aid).Scan(&ticket, &code); err != nil || ticket != "v2:example" || code != expected {
			t.Fatal("reference", ticket, code, err)
		}
	}
	check("")
	callback := func(amount string, want int) {
		values := url.Values{"type": {"13"}, "result": {"SUCCESS"}, "providerId": {aid}, "amount": {amount}, "trackingCode": {tracking}}
		req := httptest.NewRequest("POST", "/return/"+shop+"/"+aid, strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal("callback", w.Code, w.Body.String())
		}
	}
	callback("1", 400)
	cfg := s.Config.Shops[shop]
	cfg.PreviousGateways = map[string][]Gateway{"digipay": {cfg.Gateways["digipay"]}}
	rotated := cfg.Gateways["digipay"]
	rotated.Digi.Username = "rotated"
	cfg.Gateways["digipay"] = rotated
	s.Config.Shops[shop] = cfg
	next, err := New(s.DB, s.Config)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a conflicting map from before built-in names were reserved.
	next.Config.Shops[shop].Gateways["digipay"] = Gateway{Endpoint: "https://shop.example", Secret: id() + id(), Inquiry: true}
	next.paymentTransport = s.paymentTransport
	s = next
	check("")
	run := func(kind string) {
		if _, err := s.DB.Exec("UPDATE jobs SET due=now() WHERE shop=$1 AND id=$2", shop, kind+"-"+aid); err != nil {
			t.Fatal(err)
		}
		r := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}
		r.process(kind, aid)
	}
	contracttest.VerifySequence(t, s.DB, aid, "digipay", func(step string) {
		run("payment")
		if step == "confirmed" {
			check(tracking)
		} else {
			check("")
		}
	}, func() contracttest.Calls {
		return contracttest.Calls{Start: starts, Verify: verifies, Rejected: rejected}
	})
	if rejected != 1 {
		t.Fatal("rejected candidate checks", rejected)
	}
	contracttest.PaymentReplay(t, s.DB, aid, true, func() { callback("10100", 200); run("payment") })
	for _, state := range []string{"pending", "delivered"} {
		ref := ""
		if state == "delivered" {
			ref = "item-1"
		}
		req := httptest.NewRequest("PATCH", "/v1/shops/"+shop+"/orders/"+oid+"/fulfillment", strings.NewReader(`{"expected":{"status":"`+state+`","tracking":"`+ref+`"},"status":"delivered","tracking":"item-1"}`))
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal("fulfillment", w.Code, w.Body.String())
		}
	}
	for range 3 {
		run("digipay_deliver")
	}
	if starts != 1 || verifies != 2 || deliveries != 2 {
		t.Fatal(starts, verifies, deliveries)
	}
}
