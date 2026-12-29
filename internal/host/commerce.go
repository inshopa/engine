package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/inventory"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/payments"
)

func (r *request) City(province, city string) bool {
	return province != "" && city != "" && slices.Contains(r.config.Cities[province], city)
}
func (r *request) Open(ctx context.Context, shop string) error {
	if r.scope != shop {
		return unauthorized
	}
	return nil
}
func (r *request) Phone(ctx context.Context, user string) (string, error) {
	var phone string
	e := r.tx.QueryRowContext(ctx, "SELECT phone FROM buyers WHERE shop=$1 AND commerce_id=$2 AND verified", r.shop, user).Scan(&phone)
	if e == sql.ErrNoRows {
		return "", unauthorized
	}
	return phone, e
}
func (r *request) Enabled(ctx context.Context, user string) error {
	_, e := r.Phone(ctx, user)
	return e
}
func (r *request) Labels(ctx context.Context, shop, product, variant string) (map[string]string, error) {
	return catalog.Labels(ctx, r.Store, shop, product, variant)
}
func (r *request) Reserve(ctx context.Context, shop, variant string, n int64) (int64, error) {
	return inventory.Reserve(ctx, r, shop, variant, n)
}
func (r *request) Capture(context.Context, string, string) error { return nil }
func (r *request) ExpireAt(ctx context.Context, order string, at time.Time) error {
	return r.enqueue("expire", order, at)
}
func (r *request) Gateway(ctx context.Context, shop, provider string, amount int64) (string, error) {
	if _, ok := r.config.Gateways[provider]; !ok {
		return "", invalid
	}
	var gateway string
	err := r.tx.QueryRowContext(ctx, "SELECT id FROM gateway_settings WHERE shop_id=$1 AND provider=$2 AND current AND enabled AND fingerprint=$3 FOR SHARE", shop, provider, r.config.Gateways[provider].fingerprint()).Scan(&gateway)
	if err == sql.ErrNoRows {
		return "", invalid
	}
	return gateway, err
}
func (r *request) Attempt(ctx context.Context, shop, order, gateway string, amount int64, key string) (string, error) {
	aid := uuid()
	e := r.exec(`INSERT INTO payment_attempts(id,shop_id,order_id,gateway_version_id,provider,provider_mode,original_host,expected_amount_irr,idempotency_key,status,bank_order_id,callback_url)
 SELECT $1,shop_id,$3,id,provider,mode,$5,$6,$7,'initiating',CASE WHEN provider IN ('parsian','sadad','pasargad','saman','behpardakht','irankish') THEN nextval('payment_attempt_bank_order_id_seq') END,$8
 FROM gateway_settings WHERE shop_id=$2 AND id=$4 AND enabled`, aid, shop, order, gateway, r.Config.PublicURL, amount, key, r.Config.PublicURL+"/return/"+r.shop+"/"+aid)
	if e != nil {
		return "", e
	}
	return aid, r.enqueue("payment", aid, time.Now())
}

func (r *request) commerce(action string) (any, error) {
	var in struct {
		Items                       map[string]int64
		Destination                 orders.Destination
		Quote, Key, Provider, Order string
		Refund                      payments.Request
	}
	if r.read(&in) != nil {
		return nil, invalid
	}
	ctx := r.Context()
	var out any
	var result orders.Result
	e := r.atomic(func() error {
		// Resolve the session again after opening the transaction.
		err := r.tx.QueryRowContext(ctx, `SELECT b.shop_id,b.commerce_id FROM sessions s JOIN buyers b ON b.shop=s.shop AND b.id=s.buyer
    WHERE s.shop=$1 AND s.digest=$2 AND s.expires>now() FOR UPDATE OF b,s`, r.shop, digest(r.Header.Get("X-Session"))).Scan(&r.scope, &r.commerceBuyer)
		if err == sql.ErrNoRows {
			return unauthorized
		}
		if err != nil {
			return err
		}
		buyer, shop := r.commerceBuyer, r.scope
		switch action {
		case "request-refund":
			if !identifier.MatchString(in.Key) || len(in.Key) < 8 || in.Order == "" || in.Refund.Normalize() != nil {
				return invalid
			}
			raw, err := json.Marshal(in.Refund)
			if err != nil {
				return err
			}
			result, err := payments.RequestRefund(ctx, r, payments.Buyer{ShopID: shop, UserID: buyer}, in.Order, in.Key, digest(string(raw)), uuid(), uuid(), in.Refund)
			out = object{"id": result.ID, "replayed": result.Replayed}
			return err
		case "orders":
			var raw json.RawMessage
			err = r.tx.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(t ORDER BY expires DESC),'[]') FROM (
    SELECT o.id,o.status,o.quote_snapshot snapshot,o.total_irr amount,o.expires_at expires,a.id attempt,a.status payment,a.details->>'cancellation' cancellation,a.provider,c.id charge,c.disposition
    FROM orders o JOIN payment_attempts a ON a.order_id=o.id LEFT JOIN verified_charges c ON c.attempt_id=a.id WHERE o.shop_id=$1 AND o.buyer_user_id=$2) t`, shop, buyer).Scan(&raw)
			out = raw
			return err
		case "cart":
			if in.Items == nil {
				var raw json.RawMessage
				err = r.tx.QueryRowContext(ctx, `SELECT coalesce(jsonb_object_agg(i.variant_id,i.quantity),'{}') FROM carts c JOIN cart_items i ON i.cart_id=c.id WHERE c.shop_id=$1 AND c.user_id=$2`, shop, buyer).Scan(&raw)
				out = raw
				return err
			}
			if len(in.Items) > 100 {
				return invalid
			}
			if err = orders.Mutate(ctx, r, buyer, shop, "", nil); err != nil {
				return err
			}
			for id, n := range in.Items {
				if n < 1 || n > 999 {
					return invalid
				}
				if err = orders.Mutate(ctx, r, buyer, shop, id, &n); err != nil {
					return err
				}
			}
			out = in.Items
			return nil
		case "cancel":
			var status, aid, provider string
			err = r.tx.QueryRowContext(ctx, `SELECT o.status,a.id,a.provider FROM orders o JOIN payment_attempts a ON a.order_id=o.id WHERE o.shop_id=$1 AND o.buyer_user_id=$2 AND o.id=$3 FOR UPDATE OF o`, shop, buyer, in.Order).Scan(&status, &aid, &provider)
			if err != nil {
				return err
			}
			out = object{"order": in.Order}
			if status == "cancelled" {
				return nil
			}
			if status != "pending" {
				return conflict
			}
			if err = r.Release(ctx, in.Order); err != nil {
				return err
			}
			if err = r.exec("UPDATE orders SET status='cancelled' WHERE shop_id=$1 AND id=$2", shop, in.Order); err != nil {
				return err
			}
			if g := r.config.Gateways[provider]; g.Endpoint != "" && g.Cancel {
				return r.enqueue("cancel", aid, time.Now())
			}
			return nil
		case "quote":
			q, err := orders.Calculate(ctx, r, buyer, shop, in.Destination)
			if err != nil {
				return err
			}
			if err = orders.Save(ctx, r, buyer, &q); err != nil {
				return err
			}
			out = q
			return nil
		case "checkout":
			if !identifier.MatchString(in.Key) || in.Quote == "" {
				return invalid
			}
			result, err = orders.Place(ctx, r, orders.Purchase{Buyer: buyer, Shop: shop, Key: in.Key, QuoteID: in.Quote, PaymentMethod: in.Provider})
			if err != nil || result.Replacement != nil || result.Replayed {
				return err
			}
			return orders.Mutate(ctx, r, buyer, shop, "", nil)
		}
		return invalid
	})
	var code fault.Code
	if errors.As(e, &code) || result.Replacement != nil {
		return nil, conflict
	}
	if e != nil || action != "checkout" {
		return out, e
	}
	r.process("payment", result.AttemptID)
	return r.paymentInfo(result.OrderID, result.AttemptID)
}
