package contracttest

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/inventory"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/value"
)

type stock struct {
	available, changes atomic.Int64
	held               bool
	status             string
}

func (s *stock) ReserveVariantStock(_ context.Context, v inventory.ReserveVariantStockInput) (int64, error) {
	if s.available.CompareAndSwap(v.Quantity, 0) {
		return 1, nil
	}
	return 0, nil
}
func (s *stock) Changed(context.Context, string) error { s.changes.Add(1); return nil }
func (s *stock) LockHeldReservations(context.Context, inventory.LockHeldReservationsInput) ([]inventory.LockHeldReservationsRecord, error) {
	if !s.held {
		return nil, nil
	}
	return []inventory.LockHeldReservationsRecord{{ID: "r", VariantID: "v", Quantity: 1}}, nil
}
func (s *stock) ReleaseVariantStock(_ context.Context, in inventory.ReleaseVariantStockInput) (int64, error) {
	s.available.Add(in.Quantity)
	return 1, nil
}
func (s *stock) ReleaseReservation(context.Context, inventory.ReleaseReservationInput) error {
	s.held = false
	return nil
}
func (s *stock) LockBuyerOrderForCancel(context.Context, orders.LockBuyerOrderForCancelInput) (orders.LockBuyerOrderForCancelRecord, error) {
	return orders.LockBuyerOrderForCancelRecord{ShopID: "s", Status: s.status}, nil
}
func (s *stock) Release(ctx context.Context, id string) error { return inventory.Release(ctx, s, id) }
func (s *stock) CancelOrder(context.Context, orders.CancelOrderInput) error {
	s.status = "cancelled"
	return nil
}
func TestFinalUnitAndCancellation(t *testing.T) {
	ctx := context.Background()
	s := &stock{status: "pending"}
	s.available.Store(1)
	var wg sync.WaitGroup
	var units atomic.Int64
	for range 2 {
		wg.Go(func() {
			n, e := inventory.Reserve(ctx, s, "s", "v", 1)
			if e != nil {
				t.Error(e)
			}
			units.Add(n)
		})
	}
	wg.Wait()
	if units.Load() != 1 || s.changes.Load() != 1 || s.available.Load() != 0 {
		t.Fatal("guarded stock mutation")
	}
	s.held = true
	b := orders.Buyer{UserID: "buyer", ShopID: "s"}
	for range 2 {
		if e := orders.Cancel(ctx, s, b, "o"); e != nil {
			t.Fatal(e)
		}
	}
	if s.held || s.available.Load() != 1 || s.changes.Load() != 2 {
		t.Fatal("duplicate release")
	}
	s.status = "paid"
	if e := orders.Cancel(ctx, s, b, "o"); e != fault.RefundRequired {
		t.Fatal(e)
	}
}

type shipment struct {
	orders.Fulfillment
	hold   bool
	writes int
}

func (s *shipment) LockFulfillmentOrder(context.Context, orders.LockFulfillmentOrderInput) (orders.LockFulfillmentOrderRecord, error) {
	return orders.LockFulfillmentOrderRecord{Status: "paid", FulfillmentStatus: "processing", AcceptedPaymentAttemptID: value.String{Valid: true, String: "a"}, ShipmentHold: s.hold}, nil
}
func (*shipment) IsFullyRefunded(context.Context, orders.IsFullyRefundedInput) (bool, error) {
	return false, nil
}
func (*shipment) CheckTracking(context.Context, string, string, string, bool) error { return nil }
func (s *shipment) SetFulfillment(context.Context, orders.SetFulfillmentInput) error {
	s.writes++
	return nil
}
func (*shipment) Audit(context.Context, string, string, any) error { return nil }
func TestShipmentAndExpiry(t *testing.T) {
	ctx := context.Background()
	s := &shipment{hold: true}
	var input orders.Shipment
	if e := json.Unmarshal([]byte(`{"status":"shipped","tracking":"code","expected":{"status":"processing","tracking":""}}`), &input); e != nil {
		t.Fatal(e)
	}
	if e := orders.Fulfill(ctx, s, "s", "o", input); e != fault.ShipmentOnHold || s.writes != 0 {
		t.Fatal(e)
	}
	s.hold = false
	if e := orders.Fulfill(ctx, s, "s", "o", input); e != nil || s.writes != 1 {
		t.Fatal(e)
	}
	writes := 0
	effect := func(context.Context) error { writes++; return nil }
	if e := orders.Expire(ctx, "pending", instant, instant.Add(-time.Second), effect, effect); e == nil || writes != 0 {
		t.Fatal(e)
	}
	if e := orders.Expire(ctx, "pending", instant, instant, effect, effect); e != nil || writes != 2 {
		t.Fatal(e)
	}
}
