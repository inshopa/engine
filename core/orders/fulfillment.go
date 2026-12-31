package orders

import (
	"context"
	"errors"
	"strings"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

type Shipment struct {
	Status   string `json:"status"`
	Tracking string `json:"tracking"`
	Expected *struct {
		Status   string  `json:"status"`
		Tracking *string `json:"tracking"`
	} `json:"expected"`
}

var ranks = map[string]int{"pending": 0, "processing": 1, "shipped": 2, "delivered": 3}

func (b Shipment) Valid() bool {
	rank, ok := ranks[b.Status]
	return ok && len(b.Tracking) <= 500 && (rank < 2 || strings.TrimSpace(b.Tracking) != "")
}
func CanRegister(status, stage string, accepted, hold bool) bool {
	return status == "paid" && accepted && !hold && (stage == "pending" || stage == "processing")
}
func Fulfill(ctx context.Context, store Fulfillment, shop, order string, b Shipment) error {
	if !b.Valid() {
		return fault.InvalidFulfillment
	}
	rank := ranks[b.Status]
	row, e := store.LockFulfillmentOrder(ctx, LockFulfillmentOrderInput{OrderID: order, ShopID: shop})
	if errors.Is(e, value.Missing) {
		return fault.OrderNotFound
	}
	if e != nil {
		return e
	}
	old, accepted := row.FulfillmentStatus, row.AcceptedPaymentAttemptID
	if b.Expected == nil || b.Expected.Tracking == nil || b.Expected.Status == "" {
		return fault.EditSnapshotRequired
	}
	if b.Expected.Status != old || *b.Expected.Tracking != row.Tracking {
		return fault.FulfillmentChanged
	}
	if row.Status != "paid" || !accepted.Valid || rank < ranks[old] {
		return fault.FulfillmentNotAllowed
	}
	if row.ShipmentHold && rank >= ranks["shipped"] {
		return fault.ShipmentOnHold
	}
	fullyRefunded, e := store.IsFullyRefunded(ctx, IsFullyRefundedInput{AttemptID: accepted.String})
	if e != nil {
		return e
	}
	if fullyRefunded {
		return fault.OrderRefunded
	}

	if err := store.CheckTracking(ctx, shop, order, b.Tracking, rank >= ranks["shipped"]); err != nil {
		return err
	}
	if b.Status == "delivered" && old != "delivered" {
		if e := store.Delivered(ctx, shop, order, accepted.String); e != nil {
			return e
		}
	}
	if e = store.SetFulfillment(ctx, SetFulfillmentInput{FulfillmentStatus: b.Status, Tracking: b.Tracking, OrderID: order}); e != nil {
		return e
	}
	return store.Audit(ctx, "order.fulfillment", order, map[string]any{"status": b.Status})
}
