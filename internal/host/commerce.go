package host

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"inshopa.ir/engine/commercepg"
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

func (r *request) HasPaymentMethod(ctx context.Context, shop string) (bool, error) {
	if shop != r.scope {
		return false, unauthorized
	}
	methods, err := r.paymentMethods()
	return len(methods) > 0, err
}

func (r *request) Gateway(ctx context.Context, shop, provider string, amount int64) (string, error) {
	methods, err := r.paymentMethods()
	if err != nil {
		return "", err
	}
	selected, err := reconcile.SelectMethod(methods, provider, problem)
	if err != nil {
		return "", err
	}
	provider = selected.Provider
	var gateway string
	err = r.tx.QueryRowContext(ctx, "SELECT id FROM gateway_settings WHERE shop_id=$1 AND provider=$2 AND current AND enabled AND fingerprint=$3 FOR SHARE", shop, provider, r.config.Gateways[provider].fingerprint()).Scan(&gateway)
	if err == sql.ErrNoRows {
		return "", problem(409, "GATEWAY_NOT_READY", "errors.gateway_not_ready")
	}
	if err != nil {
		return "", err
	}
	if !reconcile.AcceptsAmount(selected.Mode, amount) {
		return "", problem(422, "PAYMENT_AMOUNT_UNSUPPORTED", "errors.payment_amount_unsupported")
	}
	return gateway, nil
}

func (r *request) paymentOrigin() string {
	if g := r.buyerGrant; g != nil {
		return "https://" + g.Host
	}
	return r.Config.PublicURL
}

func (r *request) Attempt(ctx context.Context, shop, order, gateway string, amount int64, key string) (string, error) {
	aid := uuid()
	origin := r.paymentOrigin()
	callback := origin + "/return/" + r.shop + "/" + aid
	if g := r.buyerGrant; g != nil {
		if g.Host != g.PaymentHost {
			return "", unauthorized
		}
		callback = origin + "/payments/engine/" + g.ID + "/" + aid
	}
	if shop != r.scope {
		return "", unauthorized
	}
	var provider, mode string
	if err := r.tx.QueryRowContext(ctx, "SELECT provider,mode FROM gateway_settings WHERE shop_id=$1 AND id=$2 AND enabled AND current FOR SHARE", shop, gateway).Scan(&provider, &mode); err != nil {
		return "", err
	}
	if r.buyerGrant != nil && (provider == "torobpay" || provider == "snapppay") {
		callback += "?provider=" + provider
	}
	err := r.Store.CreateAttempt(ctx, commercepg.Attempt{AttemptID: aid, ShopID: shop, OrderID: order, GatewayID: gateway, Provider: provider, ProviderMode: mode, OriginalHost: origin, CallbackUrl: callback, AmountIrr: amount, IdempotencyKey: key})
	if err != nil {
		return "", err
	}
	return aid, r.enqueue("payment", aid, time.Now())
}

func (r *request) CancelOrder(ctx context.Context, in orders.CancelOrderInput) error {
	if err := r.Store.CancelOrder(ctx, in); err != nil {
		return err
	}
	id, _, err := r.Store.CancellationAttempt(ctx, r.scope, in.OrderID)
	if err != nil {
		return err
	}
	g, held, err := r.remoteGateway(ctx, r.scope, id, "cancel")
	if err != nil {
		return err
	}
	if held || (g.Endpoint != "" && g.Cancel) {
		return r.enqueue("cancel", id, time.Now())
	}
	return nil
}
