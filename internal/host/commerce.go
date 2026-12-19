package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"inshopa.ir/engine/core/inventory"
	"inshopa.ir/engine/core/orders"
	"slices"
	"time"
)

type pricing struct{ *request }

func (p pricing) City(province, city string) bool {
	return city != "" && province != "" && slices.Contains(p.config.Cities[province], city)
}
func (p pricing) Open(ctx context.Context, shop string) error {
	if p.shop != shop {
		return unauthorized
	}
	return nil
}
func (p pricing) Phone(ctx context.Context, user string) (string, error) {
	var phone string
	e := p.tx.QueryRowContext(ctx, "SELECT phone FROM engine.buyers WHERE shop=$1 AND id=$2 AND verified", p.shop, user).Scan(&phone)
	if e == sql.ErrNoRows {
		return "", unauthorized
	}
	return phone, e
}
func (p pricing) GetCart(ctx context.Context, in orders.GetCartInput) (orders.GetCartRecord, error) {
	var rec orders.GetCartRecord
	e := p.tx.QueryRowContext(ctx, "SELECT buyer FROM engine.carts WHERE shop=$1 AND buyer=$2 FOR UPDATE", p.shop, in.UserID).Scan(&rec.ID)
	return rec, e
}
func (p pricing) ReadShipping(context.Context, orders.ReadShippingInput) (orders.ReadShippingRecord, error) {
	c := p.config.Shipping
	if c.LocalFeeIrr < 0 || c.OtherFeeIrr < 0 || c.LocalFeeIrr > 1e12 || c.OtherFeeIrr > 1e12 {
		return c, invalid
	}
	return c, nil
}
func (p pricing) Labels(ctx context.Context, shop, product, variant string) (map[string]string, error) {
	var title string
	e := p.tx.QueryRowContext(ctx, "SELECT title FROM engine.variants WHERE shop=$1 AND id=$2 AND product=$3", shop, variant, product).Scan(&title)
	return map[string]string{"variant": title}, e
}
func (p pricing) ListQuoteItems(ctx context.Context, in orders.ListQuoteItemsInput) ([]orders.ListQuoteItemsRecord, error) {
	rows, err := p.tx.QueryContext(ctx, `SELECT v.product,v.id,i.value::bigint,v.price,v.stock-v.reserved,p.title,p.published
 FROM engine.carts c CROSS JOIN LATERAL jsonb_each_text(c.items) i
 JOIN engine.variants v ON v.shop=c.shop AND v.id=i.key JOIN engine.products p ON p.shop=v.shop AND p.id=v.product
 WHERE c.shop=$1 AND c.buyer=$2 ORDER BY v.id FOR UPDATE OF v,p`, p.shop, in.CartID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []orders.ListQuoteItemsRecord
	for rows.Next() {
		x := orders.ListQuoteItemsRecord{ProductStatus: "published", VariantStatus: "active"}
		var published bool
		if err = rows.Scan(&x.ProductID, &x.VariantID, &x.Quantity, &x.PriceIrr, &x.StockAvailable, &x.Title, &published); err != nil {
			return nil, err
		}
		if !published || x.Quantity < 1 {
			return nil, conflict
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func (r *request) Changed(context.Context, string) error { return nil } // No platform inventory alerts in a standalone shop.
func (r *request) ReserveVariantStock(ctx context.Context, in inventory.ReserveVariantStockInput) (int64, error) {
	v, e := r.tx.ExecContext(ctx, "UPDATE engine.variants SET reserved=reserved+$3 WHERE shop=$1 AND id=$2 AND stock-reserved>=$3", in.ShopID, in.VariantID, in.Quantity)
	if e != nil {
		return 0, e
	}
	return v.RowsAffected()
}
func (r *request) commerce(action string) (any, error) {
	var in struct {
		Items                       map[string]int64
		Destination                 orders.Destination
		Quote, Key, Provider, Order string
	}
	if r.read(&in) != nil {
		return nil, invalid
	}
	ctx := r.Context()
	if action == "orders" {
		return r.listOrders(r.buyer)
	}
	if action == "cart" {
		if in.Items == nil {
			var raw []byte
			e := r.DB.QueryRowContext(ctx, "SELECT items FROM engine.carts WHERE shop=$1 AND buyer=$2", r.shop, r.buyer).Scan(&raw)
			if e == sql.ErrNoRows {
				return object{}, nil
			}
			return json.RawMessage(raw), e
		}
		if len(in.Items) > 100 {
			return nil, invalid
		}
		for v, n := range in.Items {
			if !identifier.MatchString(v) || n < 1 || n > 999 {
				return nil, invalid
			}
		}
		data, _ := json.Marshal(in.Items)
		result, e := r.DB.ExecContext(ctx, `INSERT INTO engine.carts SELECT $1,$2,$3::jsonb WHERE
 (SELECT count(*) FROM engine.variants v JOIN engine.products p ON p.shop=v.shop AND p.id=v.product
 WHERE v.shop=$1 AND p.published AND $3::jsonb ? v.id)=$4
 ON CONFLICT(shop,buyer) DO UPDATE SET items=excluded.items`, r.shop, r.buyer, string(data), len(in.Items))
		if e != nil {
			return nil, e
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return nil, invalid
		}
		return in.Items, nil
	}
	if action == "cancel" {
		e := r.atomic(func() error {
			var status string
			if e := r.tx.QueryRowContext(ctx, "SELECT status FROM engine.orders WHERE shop=$1 AND buyer=$2 AND id=$3 FOR UPDATE", r.shop, r.buyer, in.Order).Scan(&status); e != nil {
				return e
			}
			if status == "cancelled" {
				return nil
			}
			if status != "pending" {
				return conflict
			}
			if e := r.Release(ctx, in.Order); e != nil {
				return e
			}
			if e := r.exec("UPDATE engine.orders SET status='cancelled' WHERE shop=$1 AND id=$2", r.shop, in.Order); e != nil {
				return e
			}
			var aid, provider string
			if e := r.tx.QueryRowContext(ctx, "SELECT id,provider FROM engine.attempts WHERE shop=$1 AND order_id=$2", r.shop, in.Order).Scan(&aid, &provider); e != nil {
				return e
			}
			if g := r.config.Gateways[provider]; g.Endpoint != "" && g.Cancel {
				return r.enqueue("cancel", aid, time.Now())
			}
			return nil
		})
		return object{"order": in.Order}, e
	}
	var q orders.Quote
	var order, attempt string
	err := r.atomic(func() error {
		var owner string
		if err := r.tx.QueryRowContext(ctx, "SELECT id FROM engine.buyers WHERE shop=$1 AND id=$2 AND verified FOR UPDATE", r.shop, r.buyer).Scan(&owner); err != nil {
			return unauthorized
		}
		var prior orders.Quote
		if action == "checkout" {
			if !identifier.MatchString(in.Key) || in.Quote == "" {
				return invalid
			}
			var existing, provider string
			e := r.tx.QueryRowContext(ctx, `SELECT o.id,a.id,o.quote,a.provider FROM engine.orders o JOIN engine.attempts a ON (a.shop,a.order_id)=(o.shop,o.id)
 WHERE o.shop=$1 AND o.buyer=$2 AND o.request_key=$3`, r.shop, r.buyer, in.Key).Scan(&order, &attempt, &existing, &provider)
			if e == nil {
				if existing != in.Quote || provider != in.Provider {
					return conflict
				}
				return nil
			}
			if e != sql.ErrNoRows {
				return e
			}
			if _, ok := r.config.Gateways[in.Provider]; !ok {
				return invalid
			}
			var raw []byte
			e = r.tx.QueryRowContext(ctx, `SELECT snapshot FROM engine.quotes WHERE shop=$1 AND id=$2 AND buyer=$3 AND expires>now()
 AND NOT EXISTS(SELECT 1 FROM engine.orders WHERE shop=$1 AND quote=$2) FOR UPDATE`, r.shop, in.Quote, r.buyer).Scan(&raw)
			if e != nil || json.Unmarshal(raw, &prior) != nil {
				return conflict
			}
			in.Destination = prior.Destination
		}
		var e error
		q, e = orders.Calculate(ctx, pricing{r}, r.buyer, r.shop, in.Destination)
		if e != nil {
			return conflict
		}
		if action == "quote" {
			q.ID = id()
			q.ExpiresAt = time.Now().UTC().Add(10 * time.Minute)
			raw, _ := json.Marshal(q)
			return r.exec("INSERT INTO engine.quotes VALUES($1,$2,$3,$4,$5)", r.shop, q.ID, r.buyer, string(raw), q.ExpiresAt)
		}
		if orders.Fingerprint(q) != orders.Fingerprint(prior) {
			return conflict
		}
		for _, item := range q.Items {
			n, e := inventory.Reserve(ctx, r, r.shop, item.VariantID, item.Quantity)
			if e != nil {
				return e
			}
			if n != 1 {
				return conflict
			}
		}
		order, attempt = id(), id()
		expires := time.Now().UTC().Add(15 * time.Minute)
		raw, _ := json.Marshal(prior)
		if e = r.exec("INSERT INTO engine.orders VALUES ($1,$2,$3,$4,$5,$6,$7,'pending',$8)", r.shop, order, r.buyer, in.Key, in.Quote, string(raw), q.Total, expires); e != nil {
			return e
		}
		if e = r.exec("INSERT INTO engine.attempts(shop,id,order_id,provider,status) VALUES($1,$2,$3,$4,'new')", r.shop, attempt, order, in.Provider); e != nil {
			return e
		}
		if e = r.exec("DELETE FROM engine.carts WHERE shop=$1 AND buyer=$2", r.shop, r.buyer); e != nil {
			return e
		}
		if e = r.enqueue("expire", order, expires); e != nil {
			return e
		}
		return r.enqueue("payment", attempt, time.Now())
	})
	if err != nil {
		return nil, err
	}
	if action == "quote" {
		return q, nil
	}
	r.process("payment", attempt)
	return r.paymentInfo(order, attempt)
}
func (r *request) listOrders(buyer string) (any, error) {
	var raw []byte
	e := r.DB.QueryRowContext(r.Context(), `SELECT coalesce(jsonb_agg(t ORDER BY expires DESC),'[]') FROM (
 SELECT o.id,o.buyer,o.status,o.snapshot,o.amount,o.expires,a.id attempt,a.status payment,a.details->>'cancellation' cancellation,a.provider,c.id charge,c.disposition
 FROM engine.orders o JOIN engine.attempts a ON a.shop=o.shop AND a.order_id=o.id
 LEFT JOIN engine.charges c ON c.shop=a.shop AND c.attempt=a.id WHERE o.shop=$1 AND ($2='' OR o.buyer=$2)) t`, r.shop, buyer).Scan(&raw)
	return json.RawMessage(raw), e
}
