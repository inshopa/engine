package management

import (
	"errors"
	"net/http"
	"regexp"

	"inshopa.ir/engine/core/value"
)

var alertVariantID = regexp.MustCompile(`^[0-9a-fA-F]{8}-([0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}$`)

func (s Catalog[P, T]) alerts(w http.ResponseWriter, r *http.Request) {
	actor, err := s.ProductOwner(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	shop, product := r.PathValue("shopId"), r.PathValue("productId")
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		list, err := s.Read.AlertRules(ctx, shop, product)
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		s.JSON(w, 200, map[string]any{"rules": list})
		return
	}
	var b struct {
		Threshold *int64 `json:"threshold"`
		Enabled   *bool  `json:"enabled"`
	}
	if !s.Decode(w, r, &b) {
		return
	}
	id := r.PathValue("variantId")
	if b.Threshold == nil || *b.Threshold < 0 || b.Enabled == nil || !alertVariantID.MatchString(id) {
		s.Fail(w, r, s.Error(422, "INVALID_STOCK_ALERT", "errors.invalid_stock_alert"))
		return
	}
	err = s.Authorized(actor)(ctx, func(x T) error {
		err := x.SetAlert(ctx, shop, product, id, *b.Threshold, *b.Enabled)
		if errors.Is(err, value.Missing) {
			return s.Error(404, "VARIANT_NOT_FOUND", "errors.variant_not_found.not_found")
		}
		if err != nil {
			return err
		}
		return x.Changed(ctx, id)
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]bool{"saved": true})
}
