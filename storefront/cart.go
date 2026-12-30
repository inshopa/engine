package storefront

import (
	"context"
	"net/http"
	"strconv"

	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/providers/snapppay"
)

func page(r *http.Request) (int, int) {
	limit, e := strconv.Atoi(r.URL.Query().Get("limit"))
	if e != nil || limit < 1 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

type offeredQuote struct {
	SnappPayOffer *snapppay.Offer `json:"snapppay_offer,omitempty"`
	orders.Quote
}

func (s API[T, R]) buyerScope(r *http.Request, shop string) (Actor[T], error) {
	p, e := s.Authenticate(r)
	if e != nil {
		return p, e
	}
	if !p.PhoneVerified {
		return p, s.Error(403, "PHONE_VERIFICATION_REQUIRED", "errors.phone_verification_required.verify")
	}
	if p.ShopID != "" && p.ShopID != shop {
		return p, s.Error(404, "SHOP_NOT_FOUND", "errors.shop_not_found")
	}
	return p, nil
}

func (s API[T, R]) listCarts(w http.ResponseWriter, r *http.Request) {
	p, e := s.Authenticate(r)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	limit, offset := page(r)
	rows, e := orders.Carts(r.Context(), s.Read, orders.ListCartsInput{UserID: p.UserID, ShopID: p.ShopID, PageOffset: int64(offset), PageLimit: int32(limit)})
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "shop_id": row.ShopID, "revision": row.Revision, "updated_at": row.UpdatedAt})
	}
	s.JSON(w, 200, map[string]any{"carts": out})
}

func (s API[T, R]) getCart(w http.ResponseWriter, r *http.Request) {
	shop := r.PathValue("shopId")
	p, e := s.buyerScope(r, shop)
	if e != nil {
		s.Fail(w, r, e)
		return
	}

	s.writeCart(w, r, p.UserID, shop)
}

func (s API[T, R]) writeCart(w http.ResponseWriter, r *http.Request, buyer, shop string) {
	cart, e := orders.ReadCart(r.Context(), s.Read, buyer, shop)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.JSON(w, 200, cart)
}

func (s API[T, R]) putCartItem(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Quantity int64 `json:"quantity"`
	}
	if !s.Decode(w, r, &b) {
		return
	}
	if b.Quantity < 1 || b.Quantity > 999 {
		s.Fail(w, r, s.Error(400, "INVALID_QUANTITY", "errors.invalid_quantity"))
		return
	}
	s.mutateCart(w, r, &b.Quantity)
}

func (s API[T, R]) deleteCartItem(w http.ResponseWriter, r *http.Request) {
	v := int64(0)
	s.mutateCart(w, r, &v)
}

func (s API[T, R]) clearCart(w http.ResponseWriter, r *http.Request) { s.mutateCart(w, r, nil) }
func (s API[T, R]) mutateCart(w http.ResponseWriter, r *http.Request, quantity *int64) {
	shop := r.PathValue("shopId")
	p, e := s.buyerScope(r, shop)
	if e != nil {
		s.Fail(w, r, e)
		return
	}

	e = p.Within(r.Context(), func(x T) error {
		return orders.Mutate(r.Context(), x, p.UserID, shop, r.PathValue("variantId"), quantity)
	})
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.writeCart(w, r, p.UserID, shop)
}

func (s API[T, R]) createQuote(w http.ResponseWriter, r *http.Request) {
	shop := r.PathValue("shopId")
	p, e := s.buyerScope(r, shop)
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	var b struct {
		Destination orders.Destination `json:"destination"`
	}
	if !s.Decode(w, r, &b) {
		return
	}

	q, e := core.Run(r.Context(), p.Within, func(ctx context.Context, x T) (orders.Quote, error) {
		q, e := orders.Calculate(ctx, x, p.UserID, shop, b.Destination)
		if e != nil {
			return orders.Quote{}, e
		}
		e = orders.Save(ctx, x, p.UserID, &q)
		return q, e
	})
	if e != nil {
		s.Fail(w, r, e)
		return
	}
	s.JSON(w, 201, map[string]any{"quote": offeredQuote{Quote: q, SnappPayOffer: s.Offer(r, shop, q.Total)}})
}
