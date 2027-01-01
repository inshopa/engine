package storefront

import "inshopa.ir/engine/commercepg"

// CheckoutResponse projects a single buyer-scoped snapshot. Hosts supply
// their approved destination and localized message, never for unknown work.
func CheckoutResponse(order, attempt string, row commercepg.CheckoutResult) (int, map[string]any) {
	out := map[string]any{"order_id": order, "attempt_id": attempt, "payment_status": "unknown"}
	if row.Provider != "" {
		out["provider"] = row.Provider
		out["provider_mode"] = row.ProviderMode
	}
	switch row.Status {
	case "", "unknown", "initiating":
		return 202, out
	}
	out["payment_status"] = row.Status
	out["expires_at"] = row.ExpiresAt
	out["mock"] = row.ProviderMode == "mock"
	out["payment_url"] = nil
	return 200, out
}
