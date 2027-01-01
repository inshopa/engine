package host

import (
	"context"

	"inshopa.ir/engine/commercepg"
	"time"

	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/events"
	"inshopa.ir/engine/core/inventory"
	"inshopa.ir/engine/core/orders"
	p "inshopa.ir/engine/core/payments"
)

func (r *request) settle(in p.Evidence) (bool, error) {
	if (!p.Final(in.Outcome) && in.Outcome != "unknown") || in.Reference == "" {
		return false, invalid
	}
	return core.Settle(r.Context(), in, func(ctx context.Context, id string) error {
		_, err := r.DB.ExecContext(ctx, "UPDATE engine.payment_attempts SET status='unknown' WHERE shop_id=$1 AND id=$2 AND provider_reference=$3 AND expected_amount_irr=$4 AND status='pending'", r.scope, id, in.Reference, in.Amount)
		return err
	}, func(ctx context.Context, op func(*request) error) error {
		return r.atomic(func() error { return op(r) })
	})
}
func (r *request) Now() time.Time { return time.Now() }
func (r *request) NewID() string  { return uuid() }
func (r *request) LockVerificationOrder(ctx context.Context, in p.LockVerificationOrderInput) (p.LockVerificationOrderRecord, error) {
	in.ShopID = r.scope
	if in.ShopID == "" {
		if err := r.tx.QueryRowContext(ctx, "SELECT shop_uuid($1)", r.shop).Scan(&in.ShopID); err != nil {
			return p.LockVerificationOrderRecord{}, err
		}
	}
	return r.Store.LockVerificationOrder(ctx, in)
}
func (r *request) Release(ctx context.Context, order string) error {
	return inventory.Release(ctx, r, order)
}
func (r *request) Reacquire(ctx context.Context, order string) (bool, error) {
	return inventory.Reacquire(ctx, r, order)
}

// The standalone host exposes charge disposition through its orders API.
// Platform notifications, audit and support workflows belong to the private host.
func (r *request) Paid(ctx context.Context, shop, order, _ string) error {
	return r.record(ctx, shop, events.Paid, order, order)
}
func (r *request) Delivered(ctx context.Context, shop, order, aid string) error {
	return r.record(ctx, shop, events.Delivered, order, order, commercepg.OnDigiDelivery(ctx, r.tx, shop, order, aid, func(now time.Time) error {
		return r.exec(`INSERT INTO jobs(shop,id,kind,payload) VALUES ($1,'digipay_deliver-'||$2,'digipay_deliver',jsonb_build_object('key',$2::text,'date',$3::bigint))`, r.shop, aid, now.UnixMilli())
	}))
}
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
