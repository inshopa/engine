package host

import (
	"net/url"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/reconcile"
	"inshopa.ir/engine/providers/zibal"
)

// Manual recovery requires verified evidence for a new binding.
func (r *request) manualZibalReference(a operation, status string, form url.Values) error {
	ref, e := reconcile.ZibalCandidate(form, a.Attempt, a.Reference)
	if e != nil {
		if ref != "" && e == reconcile.ErrWrongReference {
			return conflict
		}
		return invalid
	}
	if ref == "" {
		return invalid
	}
	if a.Reference != "" {
		return nil
	}
	if status != "unknown" {
		return conflict
	}
	return r.bindZibal(a, ref, true)
}
func (r *request) bindZibal(a operation, ref string, manual bool) error {
	g, ok := r.config.Gateways[a.Provider]
	if !ok || a.Provider != "zibal" || g.Endpoint != "" {
		return invalid
	}
	c, e := zibal.New(zibal.Config{Transport: r.paymentTransport, Sandbox: g.Sandbox})
	if e != nil {
		return e
	}
	defer c.CloseIdleConnections()
	expected, e := reconcile.ZibalInput(g.Merchant, a.Attempt, ref, a.Amount)
	if e != nil {
		return invalid
	}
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
