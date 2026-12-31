package commercepg

import (
	"context"
	"time"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/inventory"
)

func (s Store) LockHeldReservations(ctx context.Context, in inventory.LockHeldReservationsInput) ([]inventory.LockHeldReservationsRecord, error) {
	rows, err := s.q.CommerceLockHeldReservations(ctx, dbquery.CommerceLockHeldReservationsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]inventory.LockHeldReservationsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, inventory.LockHeldReservationsRecord(v))
	}
	return out, nil
}

func (s Store) ReleaseReservation(ctx context.Context, in inventory.ReleaseReservationInput) error {
	return s.q.CommerceReleaseReservation(ctx, dbquery.CommerceReleaseReservationParams(in))
}

func (s Store) ReleaseVariantStock(ctx context.Context, in inventory.ReleaseVariantStockInput) (int64, error) {
	v, err := s.q.CommerceReleaseVariantStock(ctx, dbquery.CommerceReleaseVariantStockParams(in))
	return v, Missing(err)
}

func (s Store) ReserveVariantStock(ctx context.Context, in inventory.ReserveVariantStockInput) (int64, error) {
	v, err := s.q.CommerceReserveVariantStock(ctx, dbquery.CommerceReserveVariantStockParams(in))
	return v, Missing(err)
}

func (s Store) LockReacquisitionItems(ctx context.Context, in inventory.LockReacquisitionItemsInput) ([]inventory.LockReacquisitionItemsRecord, error) {
	rows, err := s.q.PaymentLockReacquisitionItems(ctx, dbquery.PaymentLockReacquisitionItemsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]inventory.LockReacquisitionItemsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, inventory.LockReacquisitionItemsRecord(v))
	}
	return out, nil
}

func (s Store) ReacquireVariantStock(ctx context.Context, in inventory.ReacquireVariantStockInput) (int64, error) {
	v, err := s.q.PaymentReacquireVariantStock(ctx, dbquery.PaymentReacquireVariantStockParams(in))
	return v, Missing(err)
}

func (s Store) SetEpisode(ctx context.Context, r inventory.Rule) error {
	return s.StockAlertUpdateEpisode(ctx, StockAlertUpdateEpisodeParams{ShopID: r.Shop, VariantID: r.Variant, IsLow: r.Low, Episode: r.Episode})
}
func (s Store) OpenEpisode(ctx context.Context, r inventory.Rule, id string) (time.Time, error) {
	return s.StockAlertInsertEvent(ctx, StockAlertInsertEventParams{ID: id, ShopID: r.Shop, VariantID: r.Variant, Episode: r.Episode, Available: r.Available, Threshold: r.Threshold})
}
