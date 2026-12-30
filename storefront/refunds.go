package storefront

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"

	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/management"
)

var uuid = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")

func (s API[T, R]) refunds(w http.ResponseWriter, r *http.Request) {
	p, err := s.Authenticate(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	oid, rid := r.PathValue("orderId"), r.PathValue("refundId")
	if !uuid.MatchString(oid) || rid != "" && !uuid.MatchString(rid) {
		s.Fail(w, r, s.Error(404, "NOT_FOUND", "errors.not_found.item"))
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		history, e := payments.OpenHistory(ctx, s.Read, payments.RefundScope{Actor: p.UserID, Shop: p.ShopID, Order: oid})
		if e != nil {
			s.Fail(w, r, e)
			return
		}
		limit, offset, e := management.Page(r, s.Error)
		if e != nil {
			s.Fail(w, r, e)
			return
		}
		items, e := history.List(ctx, limit, offset)
		if e != nil {
			s.Fail(w, r, e)
			return
		}
		s.JSON(w, 200, map[string]any{"items": items, "next_offset": offset + len(items)})
		return
	}
	buyer := payments.Buyer{UserID: p.UserID, ShopID: p.ShopID}
	status := 200
	if rid != "" {
		err = p.Within(ctx, func(x T) error { return payments.Withdraw(ctx, x, buyer, oid, rid) })
	} else {
		key := r.Header.Get("Idempotency-Key")
		if len(key) < 8 || len(key) > 128 {
			s.Fail(w, r, s.Error(400, "IDEMPOTENCY_REQUIRED", "errors.idempotency_required"))
			return
		}
		for _, c := range key {
			if c < 33 || c > 126 {
				s.Fail(w, r, s.Error(400, "IDEMPOTENCY_INVALID", "errors.idempotency_invalid"))
				return
			}
		}
		var body payments.Request
		if !s.Decode(w, r, &body) {
			return
		}
		if err = body.Normalize(); err != nil {
			s.Fail(w, r, err)
			return
		}
		raw, e := json.Marshal(body)
		if e != nil {
			s.Fail(w, r, e)
			return
		}
		fingerprint := fmt.Sprintf("%x", sha256.Sum256(raw))
		requestID, workflowID := s.NewID(), s.NewID()
		result, e := core.Run(ctx, p.Within, func(ctx context.Context, x T) (payments.RefundResult, error) {
			return payments.RequestRefund(ctx, x, buyer, oid, key, fingerprint, requestID, workflowID, body)
		})
		rid, err = result.ID, e
		if !result.Replayed {
			status = 201
		}
	}
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	shop, err := s.Read.BuyerOrder(ctx, p.UserID, oid)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if p.ShopID != "" && shop != p.ShopID {
		s.Fail(w, r, s.Error(404, "NOT_FOUND", "errors.not_found.item"))
		return
	}
	row, err := s.Read.SellerRefund(ctx, shop, rid)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if row.OrderID != oid {
		s.Fail(w, r, s.Error(404, "NOT_FOUND", "errors.not_found.item"))
		return
	}
	s.JSON(w, status, row)
}
