// Package storefront owns the buyer HTTP contract. Hosts authenticate callers,
// resolve shops and supply local, transaction-scoped commerce adapters.
package storefront

import (
	"context"
	"net/http"

	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/management"
	"inshopa.ir/engine/providers/snapppay"
)

type Tx interface {
	orders.Checkout
	orders.Retry
	orders.Cancellation
	payments.RequestStore
	payments.WithdrawStore
}
type Reader interface {
	catalog.Visitor
	catalog.Reader
	orders.CartReader
	payments.RefundReader
	SellerRefund(context.Context, string, string) (payments.Refund, error)
}

// Within must recheck the authenticated actor inside each transaction.
type Actor[T Tx] struct {
	orders.Buyer
	Host   string
	Within core.Within[T]
}
type API[T Tx, R orders.Reader] struct {
	management.HTTP
	Read         Reader
	Resolve      func(*http.Request) (string, error)
	Images       func(context.Context, string, string) ([]management.ProductImage, error)
	Authenticate func(*http.Request) (Actor[T], error)
	NewID        func() string
	Prepare      func(T, string) T
	Offer        func(*http.Request, string, int64) *snapppay.Offer
	Changed      func(any) error
	Payment      func(http.ResponseWriter, *http.Request, orders.Buyer, string, string)
	Refresh      func(*http.Request, orders.Buyer) error
	Orders       func() R
	Detail       func(*http.Request, R, orders.Details) map[string]any
}

func (s API[T, R]) Register(m *http.ServeMux, shop, locations http.HandlerFunc) {
	m.HandleFunc("GET /v1/storefront", shop)
	m.HandleFunc("GET /v1/locations", locations)
	m.HandleFunc("GET /v1/storefront/products", s.publicProducts)
	m.HandleFunc("GET /v1/storefront/products/{productId}", s.publicProduct)
	m.HandleFunc("GET /v1/storefront/session", s.session)
	m.HandleFunc("GET /v1/me/carts", s.listCarts)
	m.HandleFunc("GET /v1/me/carts/{shopId}", s.getCart)
	m.HandleFunc("DELETE /v1/me/carts/{shopId}", s.clearCart)
	m.HandleFunc("PUT /v1/me/carts/{shopId}/items/{variantId}", s.putCartItem)
	m.HandleFunc("DELETE /v1/me/carts/{shopId}/items/{variantId}", s.deleteCartItem)
	m.HandleFunc("POST /v1/me/carts/{shopId}/shipping-quotes", s.createQuote)
	m.HandleFunc("POST /v1/me/carts/{shopId}/checkout", s.checkout)
	m.HandleFunc("GET /v1/me/orders", s.buyerOrders)
	m.HandleFunc("GET /v1/me/orders/{orderId}", s.buyerOrder)
	m.HandleFunc("POST /v1/me/orders/{orderId}/cancellation", s.cancelOrder)
	m.HandleFunc("POST /v1/me/orders/{orderId}/payment-refresh", s.refreshBuyerPayment)
	m.HandleFunc("POST /v1/me/orders/{orderId}/payment-attempts", s.retryPayment)

	m.HandleFunc("GET /v1/me/orders/{orderId}/refund-requests", s.refunds)
	m.HandleFunc("POST /v1/me/orders/{orderId}/refund-requests", s.refunds)
	m.HandleFunc("POST /v1/me/orders/{orderId}/refund-requests/{refundId}/withdrawal", s.refunds)
}

func (s API[T, R]) session(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Session-Token") == "" {
		s.JSON(w, 200, map[string]any{"authenticated": false})
		return
	}
	p, e := s.Authenticate(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	if p.ShopID == "" {
		s.Fail(w, r, s.Error(403, "CLIENT_SCOPE_DENIED", "site_clients.scope_denied"))
		return
	}
	s.JSON(w, 200, map[string]any{"authenticated": true, "user_id": p.UserID, "phone_verified": p.PhoneVerified, "shop_id": p.ShopID, "host": p.Host})
}
