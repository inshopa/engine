package commercepg

import (
	"context"

	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/reconcile"
)

// ExecutePayment binds the purchase snapshot and independently committed
// receipt operations to the same shop and attempt as settlement. Use a pool
// or a host-locked connection, never an open transaction spanning provider I/O.
func (s Store) ExecutePayment(ctx context.Context, x reconcile.Execution, cycle payments.Cycle) (bool, error) {
	a := x.Attempt
	if x.Shop == "" || x.Order == "" || a.Attempt == "" {
		return false, reconcile.ErrConfiguration
	}
	x.LoadBasket = func(category string) (reconcile.Basket, error) {
		return s.PaymentBasket(ctx, x.Shop, x.Order, category)
	}
	x.Receipts.Save = func(n int64) error { return s.SaveMellatReceipt(ctx, x.Shop, a.Attempt, a.Reference, n) }
	x.Receipts.RememberPayping = func(n int64) ([]int64, error) { return s.PaypingCandidate(ctx, x.Shop, a.Attempt, a.Reference, n) }
	x.Receipts.ForgetPayping = func(n int64) error { return s.ForgetPayping(ctx, x.Shop, a.Attempt, n) }
	return x.Execute(ctx, cycle)
}
