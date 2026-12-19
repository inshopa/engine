package host

import (
	"context"
	"database/sql"
	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/orders"
	p "inshopa.ir/engine/core/payments"
	"time"
)

func (r *request) settle(in p.Evidence) (bool, error) {
	if in.Outcome != "success" && in.Outcome != "failed" || in.Reference == "" {
		return false, invalid
	}
	return core.Settle(r.Context(), in, nil, func(ctx context.Context, op func(*request) error) error {
		return r.atomic(func() error { return op(r) })
	})
}
func (r *request) Now() time.Time { return time.Now() }
func (r *request) NewID() string  { return id() }
func (r *request) ReadAttemptOrder(ctx context.Context, in p.ReadAttemptOrderInput) (string, error) {
	var order string
	e := r.tx.QueryRowContext(ctx, "SELECT order_id FROM engine.attempts WHERE shop=$1 AND id=$2", r.shop, in.AttemptID).Scan(&order)
	return order, e
}
func (r *request) LockVerificationOrder(ctx context.Context, in p.LockVerificationOrderInput) (p.LockVerificationOrderRecord, error) {
	var x p.LockVerificationOrderRecord
	x.ShopID = r.shop
	e := r.tx.QueryRowContext(ctx, "SELECT status,buyer,expires FROM engine.orders WHERE shop=$1 AND id=$2 FOR UPDATE", r.shop, in.OrderID).Scan(&x.Status, &x.OwnerUserID, &x.ExpiresAt)
	if e == nil && x.Status == "paid" {
		e = r.tx.QueryRowContext(ctx, "SELECT a.id FROM engine.attempts a JOIN engine.charges c ON (c.shop,c.attempt)=(a.shop,a.id) WHERE a.shop=$1 AND a.order_id=$2 AND c.disposition='accepted'", r.shop, in.OrderID).Scan(&x.AcceptedPaymentAttemptID.String)
		x.AcceptedPaymentAttemptID.Valid = e == nil
	}
	return x, e
}
func (r *request) LockAttemptAmount(ctx context.Context, in p.LockAttemptAmountInput) (p.LockAttemptAmountRecord, error) {
	var x p.LockAttemptAmountRecord
	var ref sql.NullString
	e := r.tx.QueryRowContext(ctx, "SELECT a.status,a.provider,a.reference,o.amount FROM engine.attempts a JOIN engine.orders o ON (o.shop,o.id)=(a.shop,a.order_id) WHERE a.shop=$1 AND a.id=$2 FOR UPDATE OF a", r.shop, in.AttemptID).Scan(&x.Status, &x.Provider, &ref, &x.ExpectedAmountIrr)
	x.ProviderReference.String, x.ProviderReference.Valid = ref.String, ref.Valid
	return x, e
}
func (r *request) ChargeRecorded(ctx context.Context, in p.ChargeRecordedInput) (bool, error) {
	var ok bool
	e := r.tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM engine.charges WHERE shop=$1 AND attempt=$2)", r.shop, in.AttemptID).Scan(&ok)
	return ok, e
}
func (r *request) MarkUnknown(ctx context.Context, in p.MarkUnknownInput) error {
	return r.exec("UPDATE engine.attempts SET status='unknown' WHERE shop=$1 AND id=$2", r.shop, in.AttemptID)
}
func (r *request) MarkVerified(ctx context.Context, in p.MarkVerifiedInput) error {
	return r.exec("UPDATE engine.attempts SET status='verified',reference=$3 WHERE shop=$1 AND id=$2 AND (reference IS NULL OR reference=$3)", r.shop, in.AttemptID, in.Reference.String)
}
func (r *request) MarkFailedReference(ctx context.Context, in p.MarkFailedReferenceInput) error {
	return r.exec("UPDATE engine.attempts SET status='failed',reference=$3 WHERE shop=$1 AND id=$2 AND (reference IS NULL OR reference=$3)", r.shop, in.AttemptID, in.Reference.String)
}
func (r *request) CreateVerifiedCharge(ctx context.Context, in p.CreateVerifiedChargeInput) error {
	return r.exec("INSERT INTO engine.charges VALUES($1,$2,$3,$4,$5)", r.shop, in.ChargeID, in.AttemptID, in.AmountIrr, in.Disposition)
}
func (r *request) AcceptPayment(ctx context.Context, in p.AcceptPaymentInput) error {
	return r.exec("UPDATE engine.orders SET status='paid' WHERE shop=$1 AND id=$2", r.shop, in.OrderID)
}
func (r *request) MarkResolution(ctx context.Context, in p.MarkResolutionInput) error {
	return r.exec("UPDATE engine.orders SET status='resolution' WHERE shop=$1 AND id=$2", r.shop, in.OrderID)
}
func (r *request) ExpireOrder(ctx context.Context, in p.ExpireOrderInput) error {
	return r.exec("UPDATE engine.orders SET status='expired' WHERE shop=$1 AND id=$2 AND status='pending'", r.shop, in.OrderID)
}
func (r *request) PaymentHolds(ctx context.Context, in p.ReservationsHeldInput) (bool, error) {
	var held bool
	e := r.tx.QueryRowContext(ctx, "SELECT status='pending' FROM engine.orders WHERE shop=$1 AND id=$2", r.shop, in.OrderID).Scan(&held)
	return held, e
}

// The order lock protects the reservation lifecycle. A pending order holds exactly
// the lines in its immutable quote. Lock variants in the same order as checkout.
func (r *request) stock(ctx context.Context, order string, change int, consume bool) (bool, error) {
	rows, e := r.tx.QueryContext(ctx, `SELECT v.id,(x->>'quantity')::int,v.stock-v.reserved FROM engine.orders o
 CROSS JOIN LATERAL jsonb_array_elements(o.snapshot->'items') x
 JOIN engine.variants v ON v.shop=o.shop AND v.id=x->>'variant_id'
 WHERE o.shop=$1 AND o.id=$2 ORDER BY v.id FOR UPDATE OF v`, r.shop, order)
	if e != nil {
		return false, e
	}
	defer rows.Close()
	type line struct {
		key   string
		count int
	}
	var lines []line
	for rows.Next() {
		var l line
		var free int
		if e = rows.Scan(&l.key, &l.count, &free); e != nil {
			return false, e
		}
		if change > 0 && free < l.count {
			return false, nil
		}
		lines = append(lines, l)
	}
	if e = rows.Err(); e != nil {
		return false, e
	}
	if len(lines) == 0 {
		return false, conflict
	}
	for _, l := range lines {
		debit := 0
		if consume {
			debit = l.count
		}
		if e = r.exec("UPDATE engine.variants SET reserved=reserved+$3,stock=stock-$4 WHERE shop=$1 AND id=$2", r.shop, l.key, change*l.count, debit); e != nil {
			return false, e
		}
	}
	return true, nil
}
func (r *request) Release(ctx context.Context, order string) error {
	_, e := r.stock(ctx, order, -1, false)
	return e
}
func (r *request) Reacquire(ctx context.Context, order string) (bool, error) {
	return r.stock(ctx, order, 1, false)
}
func (r *request) ConsumeReservations(ctx context.Context, in p.ConsumeReservationsInput) error {
	_, e := r.stock(ctx, in.OrderID, -1, true)
	return e
}

// The standalone host exposes charge disposition through its orders API.
// Platform notifications, audit and support workflows belong to the private host.
func (r *request) Paid(context.Context, string, string, string, string) error    { return nil }
func (r *request) Resolution(context.Context, string, string) error              { return nil }
func (r *request) Verified(context.Context, string, string, string, int64) error { return nil }
func (r *request) expire(order string) error {
	return r.atomic(func() error {
		ctx := r.Context()
		x, e := r.LockVerificationOrder(ctx, p.LockVerificationOrderInput{OrderID: order})
		if e != nil {
			return e
		}
		return orders.Expire(ctx, x.Status, x.ExpiresAt, time.Now(), func(c context.Context) error { return r.Release(c, order) }, func(c context.Context) error { return r.ExpireOrder(c, p.ExpireOrderInput{OrderID: order}) })
	})
}
