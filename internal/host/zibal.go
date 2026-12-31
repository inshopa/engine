package host

import (
	"net/url"
	"strconv"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/reconcile"
	"inshopa.ir/engine/providers/zibal"
)

// A callback may supply a candidate after a lost initiation response.
// Only an inquiry from the shop's merchant account can bind that ID.
func (r *request) zibalReference(a operation, status string, form url.Values, manual bool) error {
	if order := form.Get("orderId"); order != "" && order != a.Attempt {
		return invalid
	}
	raw := form.Get("trackId")
	if raw == "" && a.Reference != "" && !manual {
		return nil
	}
	n, e := strconv.ParseInt(raw, 10, 64)
	if e != nil || n <= 0 {
		return invalid
	}
	ref := strconv.FormatInt(n, 10)
	if a.Reference != "" {
		if a.Reference != ref {
			return conflict
		}
		return nil
	}
	if status != "unknown" {
		return conflict
	}
	g, ok := r.config.Gateways[a.Provider]
	if !ok || a.Provider != "zibal" || g.Endpoint != "" {
		return invalid
	}
	c, e := zibal.New(zibal.Config{Transport: r.paymentTransport, Sandbox: g.Sandbox})
	if e != nil {
		return e
	}
	defer c.CloseIdleConnections()
	expected := zibal.Payment{Merchant: g.Merchant, TrackID: n, AmountIRR: a.Amount, OrderID: a.Attempt}
	proof, e := c.Inquiry(r.Context(), expected)
	if e != nil {
		return e
	}
	if reconcile.Reference(expected, proof, manual) != reconcile.Matched {
		return conflict
	}
	return r.atomic(func() error {
		if _, err := commercepg.SaveStart(r.Context(), r.tx, a.paymentKey(), payments.StartResult{State: payments.Started, Reference: ref}, false); err != nil {
			return err
		}
		return r.wakePayment(a.Attempt)
	})
}
func (r *request) wakePayment(key string) error {
	return r.exec(`INSERT INTO engine.jobs(shop,id,kind,payload,due) VALUES($1,$2,'payment',jsonb_build_object('key',$3::text),now())
 ON CONFLICT(shop,id) DO UPDATE SET
 due=CASE WHEN jobs.payload ? 'running' THEN jobs.due ELSE now() END,
 payload=CASE WHEN jobs.payload ? 'running' THEN jobs.payload || '{"wake":true}'::jsonb ELSE jobs.payload END`, r.shop, "payment-"+key, key)
}
