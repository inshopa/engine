package orders

import (
	"context"
	"errors"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

type Buyer struct {
	UserID, ShopID string
	PhoneVerified  bool
}

func RetryPayment(ctx context.Context, store Retry, p Buyer, oid, key, method string) (string, error) {
	if p.UserID == "" {
		return "", ErrAccess
	}
	row, e := store.LockBuyerOrderForRetry(ctx, LockBuyerOrderForRetryInput{OrderID: oid, UserID: p.UserID})
	if errors.Is(e, value.Missing) {
		return "", ErrAccess
	}
	if e != nil {
		return "", e
	}
	shop := row.ShopID
	if p.ShopID != "" && p.ShopID != shop {
		return "", ErrAccess
	}
	if !p.PhoneVerified {
		return "", fault.PhoneVerificationRequired
	}
	prev, e := store.FindRetryAttempt(ctx, FindRetryAttemptInput{OrderID: oid, IdempotencyKey: "retry:" + key})
	if e == nil {
		if method != "" && method != prev.Provider {
			return "", fault.CheckoutKeyConflict
		}
		return prev.ID, nil
	}
	if !errors.Is(e, value.Missing) {
		return "", e
	}
	if method == "" {
		method, e = store.LastAttemptProvider(ctx, LastAttemptProviderInput{OrderID: oid})
		if e != nil {
			return "", e
		}
	}
	gateway, e := store.Gateway(ctx, shop, method, row.TotalIrr)
	if e != nil {
		return "", e
	}
	if !Pending(row.Status, row.ExpiresAt, store.Now()) {
		return "", fault.FreshOrderRequired
	}
	unsafe, e := store.HasUnfailedAttempt(ctx, HasUnfailedAttemptInput{OrderID: oid})
	if e != nil {
		return "", e
	}
	if unsafe {
		return "", fault.PaymentBeingChecked
	}
	held, e := store.ReservationsHeld(ctx, ReservationsHeldInput{OrderID: oid})
	if e != nil {
		return "", e
	}
	if !held {
		return "", fault.ReservationExpired
	}
	return store.Attempt(ctx, shop, oid, gateway, row.TotalIrr, "retry:"+key)
}
func Cancel(ctx context.Context, store Cancellation, p Buyer, oid string) error {
	if p.UserID == "" {
		return ErrAccess
	}
	row, e := store.LockBuyerOrderForCancel(ctx, LockBuyerOrderForCancelInput{OrderID: oid, UserID: p.UserID})
	if errors.Is(e, value.Missing) {
		return fault.OrderNotFound
	}
	if e != nil {
		return e
	}
	if p.ShopID != "" && p.ShopID != row.ShopID {
		return fault.OrderNotFound
	}
	if row.Status == "paid" || row.Status == "resolution" {
		return fault.RefundRequired
	}
	if row.Status == "cancelled" {
		return nil
	}
	if e = store.Release(ctx, oid); e != nil {
		return e
	}
	return store.CancelOrder(ctx, CancelOrderInput{OrderID: oid})
}
