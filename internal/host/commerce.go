package host

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/inventory"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/providers/reconcile"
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
	if provider == "" {
		methods, err := r.methods()
		if err != nil {
			return "", err
		}
		switch len(methods) {
		case 0:
			return "", problem(409, "GATEWAY_NOT_READY", "errors.gateway_not_ready")
		case 1:
			provider = methods[0]
		default:
			return "", problem(422, "PAYMENT_METHOD_REQUIRED", "errors.payment_method_required")
		}
	}
	if _, ok := r.config.Gateways[provider]; !ok {
		return "", problem(409, "GATEWAY_NOT_READY", "errors.gateway_not_ready")
	}
	var gateway string
	err := r.tx.QueryRowContext(ctx, "SELECT id FROM gateway_settings WHERE shop_id=$1 AND provider=$2 AND current AND enabled AND fingerprint=$3 FOR SHARE", shop, provider, r.config.Gateways[provider].fingerprint()).Scan(&gateway)
	if err == sql.ErrNoRows {
		return "", problem(409, "GATEWAY_NOT_READY", "errors.gateway_not_ready")
	}
	if err != nil {
		return "", err
	}
	if !r.acceptsAmount(provider, amount) {
		return "", problem(422, "PAYMENT_AMOUNT_UNSUPPORTED", "errors.payment_amount_unsupported")
	}
	return gateway, nil
}

func (r *request) Attempt(ctx context.Context, shop, order, gateway string, amount int64, key string) (string, error) {
	aid := uuid()
	origin := r.Config.PublicURL
	callback := origin + "/return/" + r.shop + "/" + aid
	if g := r.buyerGrant; g != nil {
		if g.Host != g.PaymentHost {
			return "", unauthorized
		}
		origin = "https://" + g.Host
		callback = origin + "/payments/engine/" + g.ID + "/" + aid
	}
	e := r.exec(`INSERT INTO payment_attempts(id,shop_id,order_id,gateway_version_id,provider,provider_mode,original_host,expected_amount_irr,idempotency_key,status,bank_order_id,callback_url)
 SELECT $1,shop_id,$3,id,provider,mode,$5,$6,$7,'initiating',CASE WHEN provider IN ('parsian','sadad','pasargad','saman','behpardakht','irankish') THEN nextval('payment_attempt_bank_order_id_seq') END,$8 || CASE WHEN $9 AND provider IN ('torobpay','snapppay') THEN '?provider='||provider ELSE '' END
 FROM gateway_settings WHERE shop_id=$2 AND id=$4 AND enabled`, aid, shop, order, gateway, origin, amount, key, callback, r.buyerGrant != nil)
	if e != nil {
		return "", e
	}
	return aid, r.enqueue("payment", aid, time.Now())
}

func (r *request) CancelOrder(ctx context.Context, in orders.CancelOrderInput) error {
	if err := r.Store.CancelOrder(ctx, in); err != nil {
		return err
	}
	var id, provider string
	err := r.tx.QueryRowContext(ctx, "SELECT id,provider FROM payment_attempts WHERE shop_id=$1 AND order_id=$2 ORDER BY created_at DESC,id LIMIT 1", r.scope, in.OrderID).Scan(&id, &provider)
	if err != nil {
		return err
	}
	if g := r.config.Gateways[provider]; g.Endpoint != "" && g.Cancel {
		return r.enqueue("cancel", id, time.Now())
	}
	return nil
}

func (r *request) acceptsAmount(name string, amount int64) bool {
	return r.config.Gateways[name].Endpoint != "" || reconcile.AcceptsAmount(name, amount)
}
