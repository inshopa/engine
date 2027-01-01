package management

import (
	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/payments"
	"net/http"
	"time"
)

type SellerTx interface {
	orders.Fulfillment
	payments.UpdateStore
}
type SellerRead interface {
	ShippingStore
	payments.RefundReader
	RefundReader
}

// Each host supplies its own principal, credential input and authorized
// transaction. Requests cannot select the shop scope used for data access.
type Panel[P any, T SellerTx, G any, R orders.Reader] struct {
	HTTP
	Read          SellerRead
	NewID         func() string
	Scope         func(P, *http.Request) string
	Orders        func(*http.Request, bool) (P, error)
	OrderReader   func(P) R
	Delivery      func(P) bool
	FullyRefunded func(*http.Request, P, string) (bool, error)
	Detail        func(*http.Request, R, orders.Details) map[string]any
	Within        func(P) core.Within[T]
	Refunds       func(*http.Request) (P, error)
	Actor         func(P) string
	RefundTx      func(P, string) core.Within[T]
	Shipping      func(*http.Request) (P, error)
	City          func(P, string, string) bool
	LockShipping  func(P, *http.Request, func(ShippingStore) error) error
	Images        ImageHost[P]
	Gateways      GatewayHost[P, G]
}

func (s Panel[P, T, G, R]) Register(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /v1/shops/{shopId}/products/{productId}/images/{imageId}", s.image)
	mux.HandleFunc("POST /v1/shops/{shopId}/products/{productId}/image-uploads", s.prepare)
	mux.HandleFunc("POST /v1/shops/{shopId}/products/{productId}/images", s.image)
	mux.HandleFunc("DELETE /v1/shops/{shopId}/products/{productId}/images/{imageId}", s.image)
	mux.HandleFunc("GET /v1/shops/{shopId}/orders", s.order)
	mux.HandleFunc("GET /v1/shops/{shopId}/orders/{orderId}", s.order)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/orders/{orderId}/fulfillment", s.order)
	mux.HandleFunc("GET /v1/shops/{shopId}/refund-requests", s.refund)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/refund-requests/{refundId}", s.refund)
	mux.HandleFunc("GET /v1/shops/{shopId}/shipping", s.shipping)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/shipping", s.shipping)
	mux.HandleFunc("GET /v1/shops/{shopId}/gateway-versions", s.gateway)
	mux.HandleFunc("POST /v1/shops/{shopId}/gateway-versions", s.gateway)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/payment-methods/{provider}", s.gateway)
}

func (s HTTP) result(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if status == 204 {
		w.WriteHeader(status)
		return
	}
	s.JSON(w, status, v)
}

func (s Panel[P, T, G, R]) order(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("orderId")
	p, e := s.Orders(r, id == "")
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	shop := s.Scope(p, r)
	if id == "" {
		out, e := ListOrders(r, s.OrderReader(p), orders.Scope{Shop: shop})
		s.result(w, r, 200, out, e)
		return
	}
	if r.Method == "PATCH" {
		var body orders.Shipment
		if !s.Decode(w, r, &body) {
			return
		}
		if e = Fulfill(r.Context(), s.Within(p), shop, id, body, s.Error); e != nil {
			s.Fail(w, r, e)
			return
		}
	}
	reader := s.OrderReader(p)
	d, e := orders.Get(r.Context(), reader, orders.Scope{Shop: shop, Delivery: s.Delivery(p)}, id, time.Now)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	out := s.Detail(r, reader, d)
	can := s.Delivery(p) && d.Status == "paid" && d.Accepted != nil
	if can {
		refunded, err := s.FullyRefunded(r, p, *d.Accepted)
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		can = !refunded
	}
	out["can_fulfill"] = can
	s.JSON(w, 200, out)
}

func RefundList(r *http.Request, read payments.RefundReader, scope payments.RefundScope, problem ErrorFactory) (map[string]any, error) {
	history, e := payments.OpenHistory(r.Context(), read, scope)
	if e != nil {
		return nil, e
	}
	limit, offset, e := Page(r, problem)
	if e != nil {
		return nil, e
	}
	items, e := history.List(r.Context(), limit, offset)
	return map[string]any{"items": items, "next_offset": offset + len(items)}, e
}

func (s Panel[P, T, G, R]) refund(w http.ResponseWriter, r *http.Request) {
	p, e := s.Refunds(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	shop, actor := s.Scope(p, r), s.Actor(p)
	if r.Method == "GET" || r.Method == "HEAD" {
		v, e := RefundList(r, s.Read, payments.RefundScope{Shop: shop, Actor: actor, Seller: true}, s.Error)
		s.result(w, r, 200, v, e)
		return
	}
	var b payments.Update
	if !s.Decode(w, r, &b) {
		return
	}
	v, e := Refund(r.Context(), s.RefundTx(p, shop), s.Read, actor, shop, r.PathValue("refundId"), r.Header.Get("Idempotency-Key"), b, s.NewID, s.Error)
	s.result(w, r, 200, v, e)
}

func (s Panel[P, T, G, R]) shipping(w http.ResponseWriter, r *http.Request) {
	p, e := s.Shipping(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	shop := s.Scope(p, r)
	if r.Method == "GET" || r.Method == "HEAD" {
		v, ok, e := ShippingState(r.Context(), s.Read, shop)
		if !ok && e == nil {
			s.JSON(w, 200, map[string]bool{"configured": false})
			return
		}
		s.result(w, r, 200, v, e)
		return
	}
	var b ShippingChange
	if !s.Decode(w, r, &b) {
		return
	}
	if !b.Valid(func(province, city string) bool { return s.City(p, province, city) }) {
		s.Fail(w, r, s.Error(422, "INVALID_SHIPPING", "errors.invalid_shipping"))
		return
	}
	e = s.LockShipping(p, r, func(q ShippingStore) error { return b.Apply(r.Context(), q, shop, s.Error) })
	s.result(w, r, 200, b.Shipping, e)
}
