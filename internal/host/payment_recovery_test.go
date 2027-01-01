package host

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/storefront/contracttest"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/snapppay"
	"inshopa.ir/engine/providers/torobpay"
)

// Exercise the actual checkout, provider clients, callback route and persisted
// job. Only the HTTP transport is replaced, including after recreating Server.
func TestOrderClosesDuringStart(t *testing.T) {
	for _, kind := range []string{"expired", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			probe := &providerProbe{t: t, name: "zibal", closeDuringStart: kind}
			testCheckout(t, checkoutCase{provider: "zibal", gateway: recoveryGateway(t, "zibal"), run: probe.exercise})
		})
	}
}

func directReturn(s *Server, shop, aid string) func(url.Values) int {
	return func(v url.Values) int {
		req := httptest.NewRequest("POST", "/return/"+shop+"/"+aid, strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		return w.Code
	}
}
func TestPaymentRecovery(t *testing.T) {
	for _, name := range []string{"zibal", "zarinpal", "payping", "snapppay", "torobpay", "sadad", "parsian", "pasargad", "irankish", "behpardakht", "digipay", "bale"} {
		t.Run(name, func(t *testing.T) {
			g := recoveryGateway(t, name)
			if name == "parsian" || name == "zibal" {
				t.Run("rejected_start", func(t *testing.T) {
					probe := &providerProbe{t: t, name: name, rejectStart: true}
					testCheckout(t, checkoutCase{provider: name, gateway: g, run: probe.exercise})
				})
			}
			if name != "bale" {
				t.Run("lost_start", func(t *testing.T) {
					p := &providerProbe{t: t, name: name, loseStart: true}
					testCheckout(t, checkoutCase{provider: name, gateway: g, run: p.exercise})
				})
			}
			if name != "digipay" { // TestDigiRecovery also covers fulfillment.
				t.Run("recover", func(t *testing.T) {
					p := &providerProbe{t: t, name: name}
					testCheckout(t, checkoutCase{provider: name, gateway: g, run: p.exercise})
				})
			}
		})
	}
}

func recoveryGateway(t *testing.T, name string) Gateway {
	switch name {
	case "behpardakht":
		return Gateway{Mellat: bankipg.MellatCredential{Terminal: 17, Username: "test", Password: "test"}}
	case "sadad":
		return Gateway{Sadad: bankipg.SadadCredential{MerchantID: "123", TerminalID: "777", Key: "MTIzNDU2Nzg5MDEyMzQ1Njc4OTAxMjM0"}}
	case "pasargad":
		return Gateway{Dorsa: bankipg.DorsaCredential{Username: "fixture", Password: "test", Terminal: 55123, Cluster: "dorsa2"}}
	case "irankish":
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
		if err != nil {
			t.Fatal(err)
		}
		return Gateway{IranKish: bankipg.IranKishCredential{TerminalID: "12345678", AcceptorID: "112233445566778", PassPhrase: "00112233445566778899aabbccddeeff", PublicKey: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}}
	case "snapppay":
		return Gateway{BaseURL: "https://test.example", Snapp: snapppay.Credentials{ClientID: "test", ClientSecret: "private", Username: "test", Password: "test", Category: "books"}}
	case "torobpay":
		return Gateway{Torob: torobpay.Credentials{ClientID: "test", ClientSecret: "private", Username: "test", Password: "test"}}
	case "digipay":
		return testDigiGateway()
	case "bale":
		return Gateway{Secret: id() + id()}
	case "parsian":
		return Gateway{Merchant: "153353"}
	default:
		return Gateway{Merchant: uuid()}
	}
}

func TestPaypingReportRecovery(t *testing.T) {
	p := &providerProbe{t: t, name: "payping", reportOnly: true}
	testCheckout(t, checkoutCase{provider: p.name, gateway: recoveryGateway(t, p.name), run: p.exercise})
}

func TestWalletReview(t *testing.T) {
	p := &providerProbe{t: t, name: "bale", hold: true}
	g := recoveryGateway(t, p.name)
	g.Merchant = "extra-config"
	testCheckout(t, checkoutCase{provider: p.name, gateway: g, run: p.exercise})
}

func TestMellatCandidates(t *testing.T) {
	p := &providerProbe{t: t, name: "behpardakht", multiple: true}
	testCheckout(t, checkoutCase{provider: p.name, gateway: recoveryGateway(t, p.name), run: p.exercise})
}

func TestPaypingLost(t *testing.T) {
	p := &providerProbe{t: t, name: "payping", lostPing: true}
	testCheckout(t, checkoutCase{provider: p.name, gateway: recoveryGateway(t, p.name), run: p.exercise})
}

type providerProbe struct {
	lostPing                                 bool
	hold                                     bool
	multiple                                 bool
	stage                                    bool
	reportOnly                               bool
	closeDuringStart                         string
	t                                        *testing.T
	name, aid, order, state                  string
	loseStart, rejectStart                   bool
	starts, verifies, settles, reads, offers int
	duringStart                              func(string)
	duplicate                                func()
}

func (p *providerProbe) exercise(t *testing.T, s *Server, shop, _ string, checkout func() (int, object)) {
	s.paymentTransport = p
	if p.name == "zibal" {
		p.duringStart = func(key string) {
			var claimed bool
			if err := s.DB.QueryRow("SELECT status='unknown' AND initiated_at IS NOT NULL FROM payment_attempts WHERE shop_id=shop_uuid($1) AND id=$2", shop, key).Scan(&claimed); err != nil || !claimed {
				t.Fatalf("uncommitted claim %v: %v", claimed, err)
			}
			// A second worker enters after the commit while the first is still sending.
			r := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}
			r.pay(key)
			if p.closeDuringStart != "" {
				var order string
				if err := s.DB.QueryRow("SELECT order_id,shop_id FROM payment_attempts WHERE id=$1", key).Scan(&order, &r.scope); err != nil {
					t.Fatal(err)
				}
				if p.closeDuringStart == "expired" {
					if _, err := s.DB.Exec("UPDATE orders SET expires_at=now()-interval '1 second' WHERE id=$1", order); err != nil {
						t.Fatal(err)
					}
					if err := r.expire(order); err != nil {
						t.Fatal(err)
					}
				} else if err := r.atomic(func() error {
					if err := r.Release(r.Context(), order); err != nil {
						return err
					}
					return r.CancelOrder(r.Context(), orders.CancelOrderInput{OrderID: order})
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if p.name == "behpardakht" && !p.loseStart {
		p.duringStart = func(order string) {
			var aid string
			if err := s.DB.QueryRow("SELECT id FROM payment_attempts WHERE shop_id=shop_uuid($1) AND bank_order_id=$2", shop, order).Scan(&aid); err != nil {
				t.Fatal(err)
			}
			form := url.Values{"RefId": {"MellatToken"}, "ResCode": {"0"}, "SaleOrderId": {order}, "SaleReferenceId": {"123456"}}
			if p.multiple {
				form.Set("RefId", "CandidatesToken")
				for _, n := range []string{"123454", "123455", "123456"} {
					form.Set("SaleReferenceId", n)
					if directReturn(s, shop, aid)(form) != 200 || p.verifies != 0 {
						t.Fatal("early candidate")
					}
				}
				return
			}
			req := httptest.NewRequest("POST", "/return/"+shop+"/"+aid, strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, req)
			if w.Code != 200 || p.verifies != 0 {
				t.Fatal("unbound early receipt", w.Code, p.verifies)
			}
		}
	}
	code, out := checkout()
	if p.stage && (out["provider_mode"] != "snapppay_stage" || out["payment_url"] != "https://fixture-stage.snapppay.ir/pay/session-1") {
		t.Fatal("stage checkout mode or redirect", out["provider_mode"], out["payment_url"])
	}
	if p.name == "snapppay" && p.offers != 1 {
		t.Fatalf("eligibility requests: %d", p.offers)
	}
	want := 200
	if p.loseStart {
		want = 202
	}
	if code != want || p.name != "bale" && p.starts != 1 {
		t.Fatal("checkout", code, out, p.starts)
	}
	p.aid = out["attempt_id"].(string)
	var bank bool
	var stored string
	if err := s.DB.QueryRow("SELECT bank_order_id IS NOT NULL,provider_mode FROM payment_attempts WHERE id=$1", p.aid).Scan(&bank, &stored); err != nil || bank != payments.RequiresBankOrder(p.name) || stored != out["provider_mode"] {
		t.Fatal("attempt mode or bank ID", stored, bank, err)
	}
	callback := func() {
		form := url.Values{"orderId": {p.aid}}
		path := "/return/" + shop + "/" + p.aid
		switch p.name {
		case "payping":
			if p.state == "paid" && !p.reportOnly {
				form = url.Values{"paymentCode": {"10304221-27c9-4bf8-a012-909acb3fa00a"}, "paymentRefId": {"456"}}
			}
		case "digipay":
			form = url.Values{"type": {"13"}, "result": {"SUCCESS"}, "providerId": {p.aid}, "amount": {"10100"}, "trackingCode": {"123456790"}}
		case "behpardakht":
			form = url.Values{"RefId": {"MellatToken"}, "ResCode": {"0"}, "SaleOrderId": {p.order}, "SaleReferenceId": {"123456"}}
		case "snapppay":
			form = url.Values{"state": {"OK"}, "amount": {"10100"}, "transactionId": {"S" + strings.ReplaceAll(p.aid, "-", "")}}
		case "zibal":
			form.Set("trackId", p.track())
		}
		req := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if p.name == "bale" {
			secret := s.Config.Shops[shop].Gateways["bale"].Secret
			raw, _ := json.Marshal(object{"payload": p.aid + "." + mac(secret, shop+":"+p.aid), "currency": "IRR", "amount": 10100, "receipt": "bot-" + p.aid})
			req = httptest.NewRequest("POST", "/bale/"+shop+"/"+p.aid, strings.NewReader(string(raw)))
			req.Header.Set("Authorization", "Bearer "+secret)
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal("callback", w.Code, w.Body.String())
		}
	}
	check := func(status string, want int) {
		t.Helper()
		var got string
		var charges, events int
		err := s.DB.QueryRow(`SELECT status,(SELECT count(*) FROM verified_charges WHERE attempt_id=a.id),
 (SELECT count(*) FROM commerce_events WHERE shop_id=a.shop_id AND resource_id=a.order_id AND kind='order.paid')
 FROM payment_attempts a WHERE id=$1 AND shop_id=shop_uuid($2)`, p.aid, shop).Scan(&got, &charges, &events)
		if err != nil || got != status || charges != want || events != want {
			t.Fatalf("status=%s charges=%d events=%d err=%v probe=%+v", got, charges, events, err, p)
		}
	}
	restart := func() {
		t.Helper()
		next, err := New(s.DB, s.Config)
		if err != nil {
			t.Fatal(err)
		}
		next.paymentTransport = p
		s = next
		r := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}
		if _, err := s.DB.Exec("UPDATE jobs SET due=now() WHERE shop=$1 AND id=$2", shop, "payment-"+p.aid); err != nil {
			t.Fatal(err)
		}
		r.process("payment", p.aid)
	}
	if p.lostPing {
		send := directReturn(s, shop, p.aid)
		contracttest.LostPayping(t, s.DB, p.aid, func(candidate string) {
			form := url.Values{}
			if candidate != "" {
				form.Set("paymentCode", "10304221-27c9-4bf8-a012-909acb3fa00c")
				form.Set("paymentRefId", candidate)
			}
			if code := send(form); code != 200 {
				t.Fatal(code)
			}
		}, restart, func() contracttest.Calls {
			return contracttest.Calls{Start: p.starts, Verify: p.verifies, Read: p.reads}
		})
		return
	}
	if p.multiple {
		contracttest.MellatCandidates(t, s.DB, p.aid, directReturn(s, shop, p.aid), restart, restart, func() contracttest.Calls {
			return contracttest.Calls{Start: p.starts, Verify: p.verifies, Read: p.reads, Settle: p.settles}
		})
		return
	}
	if p.closeDuringStart != "" {
		if out["payment_url"] != nil || out["payment_form"] != nil {
			t.Fatal("closed order exposed a redirect")
		}
		callback()
		contracttest.LateCharge(t, s.DB, p.aid, p.closeDuringStart, restart)
		if p.starts != 1 {
			t.Fatal(p.starts)
		}
		return
	}
	if p.rejectStart {
		check("failed", 0)
		restart()
		check("failed", 0)
		if p.starts != 1 || p.verifies != 0 {
			t.Fatal("retried rejection", p)
		}
		return
	}
	if p.loseStart {
		contracttest.PaymentReplay(t, s.DB, p.aid, false, restart)
		check("unknown", 0)
		if p.starts != 1 {
			t.Fatal("replayed initiation")
		}
		if p.name == "digipay" {
			callback()
			restart()
			check("verified", 1)
			r := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}
			a, _, err := r.load(p.aid)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err = r.persistStart(a, payments.StartResult{State: payments.Started, Reference: "v2:late", URL: "https://www.mydigipay.com/web-pay/tgs/v2:late"}); err != nil {
					t.Fatal(err)
				}
			}
			callback()
			var ticket, code string
			if err = s.DB.QueryRow("SELECT digipay_ticket,provider_reference FROM payment_attempts WHERE id=$1", p.aid).Scan(&ticket, &code); err != nil || ticket != "v2:late" || code != "123456790" || p.verifies != 1 || p.starts != 1 {
				t.Fatal("late ticket", ticket, code, err, p)
			}
			check("verified", 1)
			return
		}
		if p.name != "zibal" {
			return
		}
		// Only authenticated inquiry can rebind a missing Zibal reference.
		callback()
	} else {
		switch p.name {
		case "behpardakht", "snapppay":
			contracttest.CallbackBoundary(t, s.DB, p.aid, p.name, directReturn(s, shop, p.aid), func() contracttest.Calls {
				return contracttest.Calls{Start: p.starts, Verify: p.verifies, Read: p.reads, Settle: p.settles}
			})
		case "bale":
			secret := s.Config.Shops[shop].Gateways["bale"].Secret
			wallet := func(body object) *httptest.ResponseRecorder {
				raw, _ := json.Marshal(body)
				req := httptest.NewRequest("POST", "/bale/"+shop+"/"+p.aid, strings.NewReader(string(raw)))
				req.Header.Set("Authorization", "Bearer "+secret)
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, req)
				return w
			}
			invoice := wallet(object{})
			var details object
			if invoice.Code != 200 || json.Unmarshal(invoice.Body.Bytes(), &details) != nil || details["currency"] != "IRR" || details["amount"] != float64(10100) {
				t.Fatal("invoice", invoice.Code)
			}
			if p.hold {
				gates := s.Config.Shops[shop].Gateways
				old := gates["bale"]
				gates["bale"] = Gateway{Secret: id() + id()}
				receipt := object{"payload": details["payload"], "currency": "IRR", "amount": 10100, "receipt": "held-receipt"}

				secret = gates["bale"].Secret
				if w := wallet(receipt); w.Code != 401 {
					t.Fatal("wrong key", w.Code)
				}
				secret = old.Secret
				if w := wallet(receipt); w.Code != 409 {
					t.Fatal(w.Code)
				}
				gates["bale"] = old
				if w := wallet(receipt); w.Code != 409 {
					t.Fatal(w.Code)
				}
				contracttest.WalletHeld(t, s.DB, p.aid)
				if w := wallet(receipt); w.Code != 200 {
					t.Fatal(w.Code)
				}
				check("verified", 1)
				return
			}
			contracttest.WalletReceipts(t, s.DB, p.aid, details["payload"].(string), "bot-"+p.aid, 10100, func(payload, currency, ref string, amount int64) int {
				return wallet(object{"payload": payload, "currency": currency, "receipt": ref, "amount": amount}).Code
			})
			if wallet(object{}).Code != 409 {
				t.Fatal("paid invoice was reissued")
			}
		}
		// Re-enter the actual callback while the provider request is in flight.
		if p.name == "behpardakht" {
			cfg := s.Config.Shops[shop]
			cfg.PreviousGateways = map[string][]Gateway{p.name: {cfg.Gateways[p.name]}}
			rotated := cfg.Gateways[p.name]
			rotated.Mellat.Username = "rotated"
			cfg.Gateways[p.name] = rotated
			s.Config.Shops[shop] = cfg
			p.duplicate = callback
			// Only the early receipt is available after restart.
		}
		switch p.name {
		case "parsian", "sadad", "irankish", "pasargad", "behpardakht":
			contracttest.VerifySequence(t, s.DB, p.aid, p.name, func(step string) {
				switch step {
				case "lost-settle":
					restart()
				case "negative":
					p.state = "failed"
					restart()
				case "confirmed":
					p.state = "paid"
					if p.name == "irankish" || p.name == "pasargad" {
						callback()
					}
					restart()
				default:
					callback()
				}
			}, func() contracttest.Calls {
				return contracttest.Calls{Start: p.starts, Verify: p.verifies, Read: p.reads, Settle: p.settles}
			})
		case "zarinpal":
			callback()
			contracttest.VerifySequence(t, s.DB, p.aid, p.name, func(step string) {
				if step == "negative" {
					p.state = "failed"
					restart()
				} else {
					p.state = "paid"
					callback()
					restart()
				}
			}, func() contracttest.Calls {
				return contracttest.Calls{Start: p.starts, Verify: p.verifies, Read: p.reads}
			})
		default:
			callback()
		}
		if p.name == "zibal" || p.name == "payping" || p.name == "snapppay" || p.name == "torobpay" {
			check("pending", 0)
		}
	}
	var extra string
	switch p.name {
	case "zibal", "payping":
		// A negative provider report ends the current job. A later callback
		// can only reopen reconciliation against the saved payment.
		if !p.loseStart {
			p.state = "failed"
			restart()
			check("failed", 0)
			if p.name == "payping" {
				contracttest.PaypingRecovery(t, s.DB, p.aid, !p.reportOnly, 15, func() contracttest.Calls {
					return contracttest.Calls{Start: p.starts, Verify: p.verifies, Read: p.reads}
				}, func(ref string) { p.state = "paid"; callback() }, restart)
				return
			}
			if p.name == "zibal" {
				// A retry was dispatched before the first payment was confirmed late.
				r := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}
				a, _, err := r.load(p.aid)
				if err != nil {
					t.Fatal(err)
				}
				r.scope = a.Scope
				if err = r.atomic(func() error {
					extra, err = r.Attempt(r.Context(), a.Scope, a.Order, a.GatewayID, a.Amount, "other-charge")
					if err != nil {
						return err
					}
					claimed, err := commercepg.ClaimStart(r.Context(), r.tx, commercepg.PaymentKey{ShopID: a.Scope, OrderID: a.Order, AttemptID: extra}, a.GatewayID, a.Amount, false, func() (bool, error) { return true, nil })
					if err == nil && !claimed {
						return errors.New("retry not claimed")
					}
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			p.state = "paid"
			callback()
		}
	case "snapppay", "torobpay":
		contracttest.InstallmentRecovery(t, s.DB, p.aid, p.name, func(state string, _ bool) {
			if state == "replay" {
				callback()
				restart()
				return
			}
			p.state = state
			if state == "VERIFY" {
				callback()
			} else {
				restart()
			}
		}, func() contracttest.Calls {
			return contracttest.Calls{Start: p.starts, Read: p.reads, Verify: p.verifies, Settle: p.settles}
		})
	}
	restart()
	check("verified", 1)
	if p.name == "zibal" {
		r := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}
		a, _, err := r.load(p.aid)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range []payments.StartResult{{State: payments.Started, Reference: p.track()}, {State: payments.Rejected}} {
			if err = r.persistStart(a, v); err != nil {
				t.Fatal(err)
			}
		}
		if err = r.persistStart(a, payments.StartResult{State: payments.Started, Reference: "9000"}); !errors.Is(err, commercepg.ErrStartConflict) {
			t.Fatalf("conflicting late reply: %v", err)
		}
		check("verified", 1)
	}
	if extra != "" {
		r := &request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}
		contracttest.LateCharge(t, s.DB, extra, "extra", func() {
			if _, err := r.settle(payments.Evidence{AttemptID: extra, Reference: "7150", Amount: 10100, Outcome: "success"}); err != nil {
				t.Fatal(err)
			}
		})
	}
	before := p.verifies + p.settles + p.reads
	contracttest.PaymentReplay(t, s.DB, p.aid, true, func() { callback(); restart() })
	check("verified", 1)
	if before != p.verifies+p.settles+p.reads || p.starts > 1 {
		t.Fatal("provider called after settlement", p)
	}
	switch p.name {
	case "snapppay", "torobpay":
		if p.verifies != 1 || p.settles != 1 {
			t.Fatal("repeated installment mutation", p)
		}
	case "behpardakht":
		if p.verifies != 1 || p.reads != 1 || p.settles != 2 {
			t.Fatal("receipt not reused", p)
		}
	case "irankish", "pasargad":
		if p.verifies != 1 {
			t.Fatal("repeated confirmation", p)
		}
	}
}

func reply(body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

func (p *providerProbe) start(body string) (*http.Response, error) {
	p.starts++
	if p.loseStart {
		return nil, context.DeadlineExceeded
	}
	return reply(body)
}

func (p *providerProbe) track() string {
	switch p.closeDuringStart {
	case "expired":
		return "7140"
	case "cancelled":
		return "7141"
	}
	if p.loseStart {
		return "7124"
	}
	return "7123"
}
func (p *providerProbe) RoundTrip(req *http.Request) (*http.Response, error) {
	if p.stage && (req.URL.Scheme != "https" || req.URL.Host != "fixture-stage.snapppay.ir") {
		p.t.Fatal("stage used incorrect destination")
	}
	path := req.URL.Path
	if strings.HasSuffix(path, "/oauth/token") {
		return reply(`{"access_token":"test"}`)
	}
	switch p.name {
	case "digipay":
		if path == "/digipay/api/purchases/verify" {
			p.verifies++
			return reply(fmt.Sprintf(`{"result":{"status":0},"providerId":%q,"trackingCode":"123456790","amount":10100,"paymentGateway":10}`, p.aid))
		}
		if path == "/digipay/api/tickets/business" {
			return p.start("")
		}
	case "zibal":
		switch path {
		case "/v1/request":
			if f := p.duringStart; f != nil {
				p.duringStart = nil
				var in struct{ OrderID string }
				if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
					return nil, err
				}
				f(in.OrderID)
			}
			if p.rejectStart {
				return p.start(`{"result":102}`)
			}
			return p.start(`{"result":100,"trackId":` + p.track() + `}`)
		case "/v1/verify":
			if p.state == "failed" {
				p.verifies++
				return reply(`{"result":202,"status":3}`)
			}
			p.verifies++
			if p.verifies == 1 {
				return nil, context.DeadlineExceeded
			}
			return reply(`{"result":201}`)
		case "/v1/inquiry":
			p.reads++
			return reply(fmt.Sprintf(`{"result":100,"status":1,"orderId":%q,"trackId":`+p.track()+`,"amount":10100,"refNumber":999}`, p.aid))
		}
	case "zarinpal":
		switch path {
		case "/pg/v4/payment/request.json":
			return p.start(`{"data":{"code":100,"authority":"A` + strings.Repeat("a", 35) + `"}}`)
		case "/pg/v4/payment/inquiry.json":
			if p.state == "failed" {
				p.reads++
				return reply(`{"data":{"code":100,"status":"FAILED"}}`)
			}
			p.reads++
			if p.verifies > 0 {
				return reply(`{"data":{"code":100,"status":"VERIFIED"}}`)
			}
			return reply(`{"data":{"code":100,"status":"PAID"}}`)
		case "/pg/v4/payment/verify.json":
			p.verifies++
			if p.verifies == 1 {
				return nil, context.DeadlineExceeded
			}
			return reply(`{"data":{"code":101}}`)
		}
	case "payping":
		code := "10304221-27c9-4bf8-a012-909acb3fa00a"
		if p.lostPing {
			code = "10304221-27c9-4bf8-a012-909acb3fa00c"
		}
		if p.reportOnly {
			code = "10304221-27c9-4bf8-a012-909acb3fa00b"
		}
		switch path {
		case "/v3/pay":
			return p.start(`{"paymentCode":"` + code + `","amount":1010}`)
		case "/v3/report/" + code:
			p.reads++
			if p.lostPing {
				if p.reads >= 2 {
					return reply(fmt.Sprintf(`{"paymentStatus":15,"code":%q,"clientRefId":%q,"amount":9999,"refId":"456"}`, code, p.aid))
				}
				return nil, context.DeadlineExceeded
			}
			if p.state == "paid" && !p.reportOnly {
				return nil, context.DeadlineExceeded
			}
			status := 5
			if p.verifies > 0 {
				status = 15
			}
			if p.state == "failed" {
				status = 10
			}
			return reply(fmt.Sprintf(`{"paymentStatus":%d,"code":%q,"clientRefId":%q,"amount":10100,"refId":"123"}`, status, code, p.aid))
		case "/v3/pay/verify":
			p.verifies++
			if p.lostPing {
				var body struct{ PaymentRefID int64 }
				if json.NewDecoder(req.Body).Decode(&body) != nil {
					p.t.Fatal("wrong receipt")
				}
				if contracttest.PaypingProbe(p.t, p.verifies, body.PaymentRefID) {
					p.state = "paid"
				}
			}
			if p.state == "paid" {
				return reply(fmt.Sprintf(`{"paymentRefId":456,"code":%q,"clientRefId":%q,"amount":1010}`, code, p.aid))
			}
			return nil, context.DeadlineExceeded
		}
	case "snapppay", "torobpay":
		txn := "S" + strings.ReplaceAll(p.aid, "-", "")
		switch path {
		case "/api/online/offer/v1/eligible":
			p.offers++
			return reply(`{"successful":true,"response":{"eligible":true,"title_message":"test","description":"test"}}`)
		case "/api/online/payment/v1/token":
			p.state = "PENDING"
			host := "api.snapppay.ir"
			if p.stage {
				host = "fixture-stage.snapppay.ir"
			}
			if p.name == "torobpay" {
				host = "cpg.torobpay.com"
			}
			return p.start(`{"successful":true,"response":{"paymentToken":"token-` + host + `","paymentPageUrl":"https://` + host + `/pay/session-1","amount":10100}}`)
		case "/api/online/payment/v1/status":
			p.reads++
			return reply(fmt.Sprintf(`{"successful":true,"response":{"status":%q,"transactionId":%q,"amount":10100}}`, p.state, txn))
		case "/api/online/payment/v1/verify":
			p.verifies++
			p.state = "VERIFY"
			return reply(fmt.Sprintf(`{"successful":true,"response":{"transactionId":%q}}`, txn))
		case "/api/online/payment/v1/settle":
			p.settles++
			p.state = "SETTLE"
			return nil, context.DeadlineExceeded
		}
	default:
		return p.bank(req)
	}
	p.t.Fatalf("unexpected %s operation %s", p.name, path)
	return nil, invalid
}

func (p *providerProbe) bank(req *http.Request) (*http.Response, error) {
	switch p.name {
	case "parsian", "behpardakht":
		var env struct {
			Body struct {
				Op struct {
					XMLName xml.Name
					Order   int64 `xml:"orderId"`
					Sale    int64 `xml:"saleOrderId"`
					Receipt int64 `xml:"saleReferenceId"`
					Data    struct {
						Order int64 `xml:"OrderId"`
					} `xml:"requestData"`
				} `xml:",any"`
			} `xml:"Body"`
		}
		if e := xml.NewDecoder(req.Body).Decode(&env); e != nil {
			p.t.Fatal(e)
		}
		op := env.Body.Op
		name := op.XMLName.Local
		envelope := func(value string) string {
			if p.name == "parsian" {
				value = "<" + name + "Result>" + value + "</" + name + "Result>"
			} else {
				value = "<return>" + value + "</return>"
			}
			return fmt.Sprintf(`<Envelope xmlns="http://schemas.xmlsoap.org/soap/envelope/"><Body><%[1]sResponse xmlns="%[2]s">%[3]s</%[1]sResponse></Body></Envelope>`, name, op.XMLName.Space, value)
		}
		switch name {
		case "SalePaymentRequest":
			p.order = fmt.Sprint(op.Data.Order)
			if p.rejectStart {
				return p.start(envelope("<Status>-1</Status>"))
			}
			return p.start(envelope("<Token>7123</Token><Status>0</Status>"))
		case "ConfirmPaymentWithAmount":
			if p.order != fmt.Sprint(op.Data.Order) {
				p.t.Fatal("wrong order")
			}
			p.verifies++
			if p.verifies == 1 {
				return nil, context.DeadlineExceeded
			}
			return reply(envelope("<Token>7123</Token><Status>0</Status><RRN>6789</RRN>"))
		case "bpPayRequest":
			p.order = strconv.FormatInt(op.Order, 10)
			if p.duringStart != nil {
				p.duringStart(p.order)
			}
			if p.multiple {
				return p.start(envelope("0,CandidatesToken"))
			}
			return p.start(envelope("0,MellatToken"))
		case "bpVerifyRequest", "bpInquiryRequest", "bpSettleRequest":
			if p.multiple && op.Order == op.Sale && fmt.Sprint(op.Order) == p.order {
				switch name {
				case "bpVerifyRequest":
					p.verifies++
					switch op.Receipt {
					case 123454:
						return nil, context.DeadlineExceeded
					case 123455:
						return reply(envelope("42"))
					case 123456:
						return reply(envelope("0"))
					}
				case "bpInquiryRequest":
					if op.Receipt != 123454 {
						p.t.Fatal("wrong inquiry")
					}
					p.reads++
					return nil, context.DeadlineExceeded
				}
			}
			if p.order != fmt.Sprint(op.Order) || op.Sale != op.Order || op.Receipt != 123456 {
				p.t.Fatal("unbound proof")
			}
			switch name {
			case "bpVerifyRequest":
				p.verifies++
				if f := p.duplicate; f != nil {
					p.duplicate = nil
					f()
				}
				return nil, context.DeadlineExceeded
			case "bpInquiryRequest":
				p.reads++
				return reply(envelope("0"))
			default:
				p.settles++
				if p.settles == 1 {
					return nil, context.DeadlineExceeded
				}
				return reply(envelope("45"))
			}
		}
	case "sadad":
		var data struct{ OrderId int64 }
		if err := json.NewDecoder(req.Body).Decode(&data); err != nil {
			p.t.Fatal(err)
		}
		switch req.URL.Path {
		case "/api/v0/Request/PaymentRequest":
			p.order = fmt.Sprint(data.OrderId)
			return p.start(`{"ResCode":"0","Token":"bank-token"}`)
		case "/api/v0/Advice/Verify":
			p.verifies++
			if p.verifies == 1 {
				return nil, context.DeadlineExceeded
			}
			return reply(`{"ResCode":"100","Amount":10100,"OrderId":` + p.order + `,"RetrivalRefNo":"675673"}`)
		}
	case "pasargad":
		switch req.URL.Path {
		case "/dorsa2/token/getToken":
			return reply(`{"resultCode":0,"token":"fixture-access-token"}`)
		case "/dorsa2/api/payment/purchase":
			var data struct{ Invoice string }
			if err := json.NewDecoder(req.Body).Decode(&data); err != nil {
				p.t.Fatal(err)
			}
			p.order = data.Invoice
			return p.start(`{"resultCode":0,"data":{"urlId":"test-purchase-token","url":"https://pep.shaparak.ir/dorsa2/test-purchase-token"}}`)
		case "/dorsa2/api/payment/payment-inquiry":
			p.reads++
			status := 0
			if p.verifies > 0 {
				status = 13029
			}
			if p.state == "failed" {
				status = 13025
			}
			return reply(fmt.Sprintf(`{"resultCode":0,"data":{"status":%d,"amount":10100,"invoice":%q,"url":"test-purchase-token","referenceNumber":"98123"}}`, status, p.order))
		case "/dorsa2/api/payment/confirm-transactions":
			p.verifies++
			return nil, context.DeadlineExceeded
		}
	case "irankish":
		switch req.URL.Path {
		case "/api/v3/tokenization/make":
			var data struct{ Request struct{ RequestID string } }
			if err := json.NewDecoder(req.Body).Decode(&data); err != nil {
				p.t.Fatal(err)
			}
			p.order = data.Request.RequestID
			return p.start(`{"status":true,"responseCode":"00","result":{"token":"test_token-ik"}}`)
		case "/api/v3/inquiry/single":
			p.reads++
			return reply(fmt.Sprintf(`{"status":true,"responseCode":"00","result":{"tokenIdentity":"test_token-ik","terminalId":"12345678","acceptorId":"112233445566778","responseCode":"00","transactionType":"Purchase","amount":10100,"requestId":%q,"retrievalReferenceNumber":"987654321012","systemTraceAuditNumber":"654321","isVerified":%t,"isReversed":%t}}`, p.order, p.verifies > 0 && p.state != "failed", p.state == "failed"))
		case "/api/v3/confirmation/purchase":
			p.verifies++
			return nil, context.DeadlineExceeded
		}
	}
	p.t.Fatalf("unexpected %s call %s", p.name, req.URL.Path)
	return nil, invalid
}
