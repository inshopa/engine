package commercepg

import (
	"context"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/orders"
)

func (s Store) Attempts(ctx context.Context, id string) ([]orders.Attempt, error) {
	rows, err := s.q.PaymentListOrderAttempts(ctx, dbquery.PaymentListOrderAttemptsParams{OrderID: id})
	if err != nil {
		return nil, err
	}
	out := make([]orders.Attempt, 0, len(rows))
	for _, r := range rows {
		a := orders.Attempt{ID: r.ID, Provider: r.Provider, Mode: r.ProviderMode, Status: r.Status, Amount: r.ExpectedAmountIrr}
		if r.VerifiedAt.Valid {
			a.Verified = &r.VerifiedAt.Time
		}
		out = append(out, a)
	}
	return out, nil
}
func (s Store) Charges(ctx context.Context, id string) ([]orders.Charge, error) {
	rows, err := s.q.PaymentListOrderCharges(ctx, dbquery.PaymentListOrderChargesParams{OrderID: id})
	if err != nil {
		return nil, err
	}
	out := make([]orders.Charge, 0, len(rows))
	for _, r := range rows {
		out = append(out, orders.Charge{ID: r.ID, Provider: r.Provider, Mode: r.ProviderMode, Amount: r.AmountIrr, AttemptID: r.AttemptID, Disposition: r.Disposition})
	}
	return out, nil
}
func (s Store) Items(ctx context.Context, id string) ([]orders.Item, error) {
	rows, err := s.q.CommerceListOrderItems(ctx, dbquery.CommerceListOrderItemsParams{OrderID: id})
	if err != nil {
		return nil, err
	}
	out := make([]orders.Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, orders.Item{ID: r.ID, ProductID: r.ProductID, VariantID: r.VariantID, Quantity: r.Quantity, UnitPrice: r.UnitPriceIrr, Title: r.Title, SKU: r.Sku, Options: r.Options, Restocked: r.RestockedQuantity})
	}
	return out, nil
}
func (s Store) Held(ctx context.Context, id string) (bool, error) {
	return s.q.CommerceReservationsHeld(ctx, dbquery.CommerceReservationsHeldParams{OrderID: id})
}
