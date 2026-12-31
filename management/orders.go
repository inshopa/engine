package management

import (
	"encoding/json"
	"net/http"
	"strconv"

	"inshopa.ir/engine/core/orders"
)

// ListPage normalizes the lenient list parameters used by both hosts.
// Catalog and refund endpoints have separate pagination contracts.
func ListPage(r *http.Request) (int, int) {
	limit, e := strconv.Atoi(r.URL.Query().Get("limit"))
	if e != nil || limit < 1 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	offset, e := strconv.Atoi(r.URL.Query().Get("offset"))
	if e != nil || offset < 0 {
		offset = 0
	}
	return limit, offset
}

// ListOrders preserves the caller's authorized shop and buyer scope.
func ListOrders(r *http.Request, read orders.Reader, scope orders.Scope) (map[string]any, error) {
	limit, offset := ListPage(r)
	rows, err := orders.List(r.Context(), read, scope, limit, offset)
	if err != nil {
		return nil, err
	}
	return map[string]any{"orders": orderList(rows)}, nil
}

func orderList(rows []orders.Summary) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "shop_id": row.ShopID, "shop_name": row.ShopName, "status": row.Status,
			"fulfillment_status": row.Fulfillment, "shipment_hold": row.Hold, "total_irr": row.Total,
			"currency": "IRR", "created_at": row.Created, "expires_at": row.Expires,
		})
	}
	return out
}
func OrderDetail(d orders.Details, contact json.RawMessage, checking string) map[string]any {
	attempts := make([]any, 0, len(d.Attempts))
	for _, a := range d.Attempts {
		attempts = append(attempts, map[string]any{"provider": a.Provider, "provider_mode": a.Mode, "id": a.ID, "status": a.Status, "verified_at": a.Verified, "amount_irr": a.Amount})
	}
	charges := make([]any, 0, len(d.Charges))
	for _, row := range d.Charges {
		charge := map[string]any{"provider": row.Provider, "provider_mode": row.Mode, "id": row.ID, "attempt_id": row.AttemptID, "amount_irr": row.Amount, "disposition": row.Disposition}
		if row.Provider == "bale" {
			charge["confirmation_source"] = "seller_bot"
		}
		charges = append(charges, charge)
	}
	message := ""
	if d.Checking {
		message = checking
	}

	items := make([]any, 0, len(d.Items))
	for _, row := range d.Items {
		items = append(items, map[string]any{
			"id": row.ID, "product_id": row.ProductID, "variant_id": row.VariantID, "quantity": row.Quantity,
			"unit_price_irr": row.UnitPrice, "title": row.Title, "sku": row.SKU,
			"options": json.RawMessage(row.Options), "restocked_quantity": row.Restocked,
		})
	}

	out := map[string]any{
		"id": d.ID, "shop_id": d.ShopID, "shop_name": d.ShopName, "seller_contact": json.RawMessage(contact),
		"status": d.Status, "fulfillment_status": d.Fulfillment, "shipment_hold": d.Hold, "tracking": d.Tracking,
		"total_irr": d.Total, "shipping_irr": d.Shipping, "currency": "IRR", "accepted_payment_attempt_id": d.Accepted,
		"created_at": d.Created, "expires_at": d.Expires, "buyer": d.Buyer, "snapshot": d.Snapshot, "items": items,
		"attempts": attempts, "charges": charges, "payment_being_checked": d.Checking, "message": message,
	}
	return out
}
