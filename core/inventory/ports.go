package inventory

import (
	"context"
)

type ReleaseStore interface {
	LockHeldReservations(ctx context.Context, in LockHeldReservationsInput) ([]LockHeldReservationsRecord, error)
	ReleaseReservation(ctx context.Context, in ReleaseReservationInput) error
	ReleaseVariantStock(ctx context.Context, in ReleaseVariantStockInput) (int64, error)
	Changed(context.Context, string) error
}
type Reacquisition interface {
	LockReacquisitionItems(ctx context.Context, in LockReacquisitionItemsInput) ([]LockReacquisitionItemsRecord, error)
	ReacquireVariantStock(ctx context.Context, in ReacquireVariantStockInput) (int64, error)
	Changed(context.Context, string) error
}
type Reservation interface {
	ReserveVariantStock(ctx context.Context, in ReserveVariantStockInput) (int64, error)
	Changed(context.Context, string) error
}
type LockHeldReservationsInput struct {
	OrderID string
}

type LockHeldReservationsRecord struct {
	ID        string
	VariantID string
	Quantity  int64
}

type ReleaseReservationInput struct {
	ReservationID string
}

type ReleaseVariantStockInput struct {
	Quantity  int64
	VariantID string
}

type ReserveVariantStockInput struct {
	Quantity  int64
	VariantID string
	ShopID    string
}

type LockReacquisitionItemsInput struct {
	OrderID string
}

type LockReacquisitionItemsRecord struct {
	VariantID      string
	Quantity       int64
	StockAvailable int64
}

type ReacquireVariantStockInput struct {
	Quantity  int64
	VariantID string
}
