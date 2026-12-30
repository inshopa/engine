package storefront

import (
	"context"
	"net/http"
	"strings"
	"time"

	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/management"
)

func (s API[T, R]) idem(r *http.Request) (string, error) {
	k := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(k) < 8 || len(k) > 128 {
		return "", s.Error(400, "IDEMPOTENCY_KEY_REQUIRED", "errors.idempotency_key_required")
	}
	return k, nil
}

func (s API[T, R]) checkout(w http.ResponseWriter, r *http.Request) {
	shop := r.PathValue("shopId")
	p, e := s.buyerScope(r, shop)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	key, e := s.idem(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	var b struct {
		QuoteID          string `json:"quote_id"`
		PaymentMethod    string `json:"payment_method"`
		AnalyticsSession string `json:"analytics_session"`
	}
	if !s.Decode(w, r, &b) {
		return
	}
	if b.QuoteID == "" {
		s.Fail(w, r, s.Error(400, "QUOTE_REQUIRED", "errors.quote_required"))
		return
	}

	result, e := core.Run(r.Context(), p.Within, func(ctx context.Context, x T) (orders.Result, error) {
		x = s.Prepare(x, b.AnalyticsSession)
		return orders.Place(ctx, x, orders.Purchase{Buyer: p.UserID, Shop: shop, Key: key, QuoteID: b.QuoteID, PaymentMethod: b.PaymentMethod})
	})
	if e != nil {
		s.Fail(w, r, e)
		return
	}

	if q := result.Replacement; q != nil {
		changed := offeredQuote{Quote: *q, SnappPayOffer: s.Offer(r, shop, q.Total)}
		s.Fail(w, r, s.Changed(changed))
		return
	}

	s.Payment(w, r, result.OrderID, result.AttemptID)
}

func (s API[T, R]) retryPayment(w http.ResponseWriter, r *http.Request) {
	key, e := s.idem(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	p, e := s.Authenticate(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	var b struct {
		PaymentMethod string `json:"payment_method"`
	}
	if r.ContentLength != 0 && !s.Decode(w, r, &b) {
		return
	}
	oid := r.PathValue("orderId")

	aid, e := core.Run(r.Context(), p.Within, func(ctx context.Context, x T) (string, error) {

		return orders.RetryPayment(ctx, x, p.Buyer, oid, key, b.PaymentMethod)
	})
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.Payment(w, r, oid, aid)
}

func (s API[T, R]) cancelOrder(w http.ResponseWriter, r *http.Request) {
	p, e := s.Authenticate(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	oid := r.PathValue("orderId")

	e = p.Within(r.Context(), func(x T) error { return orders.Cancel(r.Context(), x, p.Buyer, oid) })
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.writeBuyerOrder(w, r, p.Buyer)
}

func (s API[T, R]) buyerOrders(w http.ResponseWriter, r *http.Request) {
	p, e := s.Authenticate(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	limit, offset := page(r)
	rows, e := orders.List(r.Context(), s.Orders(), orders.Scope{Buyer: p.UserID, Shop: p.ShopID}, limit, offset)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.JSON(w, 200, map[string]any{"orders": management.OrderList(rows)})
}

func (s API[T, R]) refreshBuyerPayment(w http.ResponseWriter, r *http.Request) {
	p, e := s.Authenticate(r)
	if e == nil {
		e = s.Refresh(r, p.Buyer)
	}
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.writeBuyerOrder(w, r, p.Buyer)
}

func (s API[T, R]) buyerOrder(w http.ResponseWriter, r *http.Request) {
	p, e := s.Authenticate(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.writeBuyerOrder(w, r, p.Buyer)
}

func (s API[T, R]) writeBuyerOrder(w http.ResponseWriter, r *http.Request, p orders.Buyer) {
	reader := s.Orders()
	d, e := orders.Get(r.Context(), reader, orders.Scope{Buyer: p.UserID, Shop: p.ShopID, Delivery: true}, r.PathValue("orderId"), time.Now)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.JSON(w, 200, s.Detail(r, reader, d))
}
