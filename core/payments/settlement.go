package payments

import (
	"context"
)

// Disposition decides whether the verified money can pay for this order.
// A late payment must reclaim every line before the order can be accepted.
func Disposition(ctx context.Context, s Settlement, orderID, attempt string, order LockVerificationOrderRecord) (string, error) {
	if order.Status == "pending" && !s.Now().Before(order.ExpiresAt) {
		if err := s.Release(ctx, orderID); err != nil {
			return "", err
		}
		if err := s.ExpireOrder(ctx, ExpireOrderInput{OrderID: orderID}); err != nil {
			return "", err
		}
		order.Status = "expired"
	}
	if order.AcceptedPaymentAttemptID.Valid {
		if order.AcceptedPaymentAttemptID.String != attempt {
			return "extra", nil
		}
		return "accepted", nil
	}
	if order.Status == "cancelled" {
		return "cancelled", nil
	}
	held, err := s.PaymentHolds(ctx, ReservationsHeldInput{OrderID: orderID})
	if err != nil {
		return "", err
	}
	if !held {
		ok, err := s.Reacquire(ctx, orderID)
		if err != nil {
			return "", err
		}
		if !ok {
			return "stock_unavailable", nil
		}
	}
	return "accepted", nil
}
