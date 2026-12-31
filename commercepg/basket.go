package commercepg

import (
	"context"
	"database/sql"
	"encoding/json"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/providers/reconcile"
)

type Basket struct {
	Phone       string
	Destination orders.Destination
	Shipping    int64
	Lines       []reconcile.Line
}

// PaymentBasket uses only committed purchase data. The category fallback belongs
// to the selected gateway version and can differ on a new attempt.
func (s Store) PaymentBasket(ctx context.Context, shop, order, category string) (Basket, error) {
	rows, err := s.q.PaymentBasket(ctx, dbquery.PaymentBasketParams{ShopID: shop, OrderID: order})
	if err != nil {
		return Basket{}, err
	}
	if len(rows) == 0 {
		return Basket{}, sql.ErrNoRows
	}
	var buyer struct {
		Phone       string
		Destination orders.Destination
	}
	if err = json.Unmarshal(rows[0].BuyerSnapshot, &buyer); err != nil {
		return Basket{}, err
	}
	b := Basket{Phone: buyer.Phone, Destination: buyer.Destination, Shipping: rows[0].ShippingIrr}
	for _, r := range rows {
		var m struct {
			Brand, Category string
			Type            int16
			Commission      int
		}
		if err = json.Unmarshal(r.Metadata, &m); err != nil {
			return Basket{}, err
		}
		if m.Category == "" {
			m.Category = category
		}
		if m.Commission == 0 {
			m.Commission = 100
		}
		b.Lines = append(b.Lines, reconcile.Line{Product: r.ProductID, Variant: r.VariantID, Quantity: r.Quantity, Name: r.Title, Price: r.UnitPriceIrr, Brand: m.Brand, ProductType: m.Type, Category: m.Category, Commission: m.Commission})
	}
	return b, nil
}
