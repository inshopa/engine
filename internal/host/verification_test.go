package host

import (
	p "inshopa.ir/engine/core/payments"
	shared "inshopa.ir/engine/providers/reconcile/contracttest"
	"inshopa.ir/engine/storefront/contracttest"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSharedVerification(t *testing.T) {
	testCheckout(t, checkoutCase{provider: "zibal", gateway: recoveryGateway(t, "zibal"), run: func(t *testing.T, s *Server, shop, key string, checkout func() (int, object)) {
		shared.Preflight(t)
		id := contracttest.ZibalVerification(t, s.DB, 10100, func(rt http.RoundTripper) { s.paymentTransport = rt }, func() map[string]any { _, o := checkout(); return o }, func(id string) {
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/return/"+shop+"/"+id+"?trackId=777777", nil))
			if w.Code != 200 {
				t.Fatal(w.Code)
			}
		}, func(id string, _ bool) {
			if _, err := s.DB.Exec("UPDATE jobs SET due=now() WHERE shop=$1 AND id=$2", shop, "payment-"+id); err != nil {
				t.Fatal(err)
			}
			next, err := New(s.DB, s.Config)
			if err != nil {
				t.Fatal(err)
			}
			next.paymentTransport = s.paymentTransport
			(&request{Server: next, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}).process("payment", id)
		}, func(id string) {
			(&request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}).process("payment", id)
		})
		shared.Settled(t, s.DB, id, func(v p.Evidence) (bool, error) {
			return (&request{Server: s, Request: httptest.NewRequest("GET", "/", nil), shop: shop, config: s.Config.Shops[shop]}).settle(v)
		})
	}})
}

func TestBuyerRefresh(t *testing.T) {
	testCheckout(t, checkoutCase{provider: "zibal", gateway: recoveryGateway(t, "zibal"), refresh: true})
}
