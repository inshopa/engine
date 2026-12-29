package management

import (
	"context"
	"errors"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/value"
)

type Shipping struct {
	OriginProvince string `json:"origin_province"`
	OriginCity     string `json:"origin_city"`
	Coverage       string `json:"coverage"`
	LocalFeeIRR    int64  `json:"local_fee_irr"`
	OtherFeeIRR    int64  `json:"other_fee_irr"`
}

type ShippingChange struct {
	Shipping
	Expected *struct {
		Configured *bool `json:"configured"`
		Shipping
	} `json:"expected"`
}
type ShippingStore interface {
	ReadShipping(context.Context, orders.ReadShippingInput) (orders.ReadShippingRecord, error)
	SetShipping(context.Context, string, orders.ReadShippingRecord) error
}

func ShippingState(ctx context.Context, s ShippingStore, shop string) (Shipping, bool, error) {
	row, e := s.ReadShipping(ctx, orders.ReadShippingInput{ShopID: shop})
	if errors.Is(e, value.Missing) {
		return Shipping{}, false, nil
	}
	return Shipping{row.OriginProvince, row.OriginCity, row.Coverage, row.LocalFeeIrr, row.OtherFeeIrr}, true, e
}
func (in ShippingChange) Valid(city func(string, string) bool) bool {
	return city(in.OriginProvince, in.OriginCity) && (in.Coverage == "local" || in.Coverage == "iran") && in.LocalFeeIRR >= 0 && in.LocalFeeIRR <= 1e12 && in.OtherFeeIRR >= 0 && in.OtherFeeIRR <= 1e12
}

// Apply runs after the host locks the shop, including the first configuration.
func (in ShippingChange) Apply(ctx context.Context, s ShippingStore, shop string, problem func(int, string, string) error) error {
	if in.Expected == nil || (in.Expected.Configured != nil && (*in.Expected.Configured || in.Expected.Shipping != (Shipping{}))) || (in.Expected.Configured == nil && in.Expected.Coverage == "") {
		return problem(422, "EDIT_SNAPSHOT_REQUIRED", "errors.edit_snapshot_required")
	}
	current, ok, e := ShippingState(ctx, s, shop)
	if e != nil {
		return e
	}
	if ok != (in.Expected.Configured == nil) || current != in.Expected.Shipping {
		return problem(409, "SHIPPING_CHANGED", "errors.shipping_changed")
	}
	return s.SetShipping(ctx, shop, orders.ReadShippingRecord{OriginProvince: in.OriginProvince, OriginCity: in.OriginCity, Coverage: in.Coverage, LocalFeeIrr: in.LocalFeeIRR, OtherFeeIrr: in.OtherFeeIRR})
}
