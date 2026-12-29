package management

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/payments"
	"net/http"
	"strconv"
	"strings"
)

type ErrorFactory func(int, string, string) error

func Fulfill[T orders.Fulfillment](ctx context.Context, within core.Within[T], shop, id string, b orders.Shipment, problem ErrorFactory) error {
	if !b.Valid() {
		return problem(400, "INVALID_FULFILLMENT", "errors.invalid_fulfillment")
	}
	return within(ctx, func(x T) error { return orders.Fulfill(ctx, x, shop, id, b) })
}

type RefundReader interface {
	SellerRefund(context.Context, string, string) (payments.Refund, error)
}

func Refund[T payments.UpdateStore](ctx context.Context, within core.Within[T], read RefundReader, actor, shop, id, key string, b payments.Update, newID func() string, problem ErrorFactory) (map[string]any, error) {
	b.ExternalNamespace = strings.TrimSpace(b.ExternalNamespace)
	b.ExternalReference = strings.TrimSpace(b.ExternalReference)
	if e := payments.Validate(b); e != nil {
		return nil, e
	}
	if b.Action == "record_return" {
		if len(key) < 8 || len(key) > 128 {
			return nil, problem(400, "IDEMPOTENCY_REQUIRED", "errors.idempotency_required")
		}
		for _, c := range key {
			if c < 33 || c > 126 {
				return nil, problem(400, "IDEMPOTENCY_INVALID", "errors.idempotency_invalid")
			}
		}
	} else {
		key = ""
	}
	raw, e := json.Marshal(struct {
		ID   string          `json:"refund_id"`
		Body payments.Update `json:"body"`
	}{id, b})
	if e != nil {
		return nil, e
	}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(raw))
	outcome := newID()
	result, e := core.Run(ctx, within, func(ctx context.Context, x T) (payments.RefundResult, error) {
		return payments.UpdateRefund(ctx, x, actor, shop, id, key, fingerprint, outcome, b)
	})
	if e != nil {
		return nil, e
	}
	v, e := read.SellerRefund(ctx, shop, id)
	if e != nil {
		return nil, e
	}
	var oid any
	if b.Action == "record_return" {
		oid = result.ID
	}
	return map[string]any{"refund": v, "outcome_id": oid, "replayed": result.Replayed}, nil
}

type ImagePatch struct {
	Cover    bool    `json:"cover"`
	AltText  *string `json:"alt_text"`
	Expected *string `json:"expected"`
}

func (in ImagePatch) Valid() bool {
	return in.Cover != (in.AltText != nil) && (in.Expected == nil) == (in.AltText == nil) && (in.AltText == nil || len([]rune(*in.AltText)) <= 500)
}

type Gallery interface {
	MoveCover(context.Context, string, string, string) (int64, error)
	SetAlt(context.Context, string, string, string, string, string) (int64, error)
}

func (in ImagePatch) Apply(ctx context.Context, q Gallery, shop, product, image string, problem ErrorFactory) error {
	if !in.Valid() {
		return problem(422, "INVALID_PRODUCT", "errors.invalid_product")
	}
	if in.Cover {
		count, e := q.MoveCover(ctx, shop, product, image)
		if e == nil && count == 0 {
			return problem(404, "IMAGE_NOT_FOUND", "errors.image_not_found")
		}
		return e
	}
	count, e := q.SetAlt(ctx, shop, product, image, strings.TrimSpace(*in.AltText), *in.Expected)
	if e == nil && count == 0 {
		return problem(409, "PRODUCT_CHANGED", "errors.product_changed")
	}
	return e
}
func Page(r *http.Request, E ErrorFactory) (int, int, error) {
	limit, offset := 50, 0
	var err error
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return 0, 0, E(400, "PAGINATION_INVALID", "errors.pagination_invalid.limit_invalid")
		}
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > 1000000 {
			return 0, 0, E(400, "PAGINATION_INVALID", "errors.pagination_invalid.page_invalid")
		}
	}
	return limit, offset, nil
}
