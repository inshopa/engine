package inventory

import (
	"context"
)

// Every successful stock change evaluates the host's alert policy in the
// same transaction. An unsuccessful guarded update has no such effect.
func Changed(ctx context.Context, s interface {
	Changed(context.Context, string) error
}, v string, n int64, err error) (int64, error) {
	if err != nil || n == 0 {
		return n, err
	}
	return n, s.Changed(ctx, v)
}
func Reserve(ctx context.Context, s Reservation, shop, v string, qty int64) (int64, error) {
	n, err := s.ReserveVariantStock(ctx, ReserveVariantStockInput{Quantity: qty, VariantID: v, ShopID: shop})
	return Changed(ctx, s, v, n, err)
}
func Release(ctx context.Context, s ReleaseStore, order string) error {
	rows, e := s.LockHeldReservations(ctx, LockHeldReservationsInput{OrderID: order})
	if e != nil {
		return e
	}
	for _, r := range rows {
		n, e := s.ReleaseVariantStock(ctx, ReleaseVariantStockInput{Quantity: r.Quantity, VariantID: r.VariantID})
		if _, e = Changed(ctx, s, r.VariantID, n, e); e != nil {
			return e
		}
		if e = s.ReleaseReservation(ctx, ReleaseReservationInput{ReservationID: r.ID}); e != nil {
			return e
		}
	}
	return nil
}
func Reacquire(ctx context.Context, s Reacquisition, order string) (bool, error) {
	rows, e := s.LockReacquisitionItems(ctx, LockReacquisitionItemsInput{OrderID: order})
	if e != nil || len(rows) == 0 {
		return false, e
	}
	for _, r := range rows {
		if r.StockAvailable < r.Quantity {
			return false, nil
		}
	}
	for _, r := range rows {
		n, e := s.ReacquireVariantStock(ctx, ReacquireVariantStockInput{VariantID: r.VariantID, Quantity: r.Quantity})
		if _, e = Changed(ctx, s, r.VariantID, n, e); e != nil {
			return false, e
		}
	}
	return true, nil
}
