package orders

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

type Purchase struct{ Buyer, Shop, Key, QuoteID, PaymentMethod string }
type Result struct {
	OrderID, AttemptID string
	Replayed           bool
	Replacement        *Quote
}

// Place runs inside the host transaction. A replacement quote commits before
// the host asks the buyer to review the changed terms.
func Place(ctx context.Context, store Checkout, b Purchase) (Result, error) {
	var result Result
	if b.Buyer == "" || b.Shop == "" {
		return result, ErrAccess
	}
	err := place(ctx, store, b, &result)
	if err != nil {
		return Result{}, err
	}
	return result, nil
}
func place(ctx context.Context, store Checkout, b Purchase, result *Result) error {
	shop, key := b.Shop, b.Key
	if err := store.Enabled(ctx, b.Buyer); err != nil {
		return err
	}
	requestHash := Digest(b.QuoteID)
	if b.PaymentMethod != "" {
		requestHash = Digest(b.QuoteID + "|" + b.PaymentMethod)
	}

	prev, e := store.GetIdempotentOrder(ctx, GetIdempotentOrderInput{UserID: b.Buyer, ShopID: shop, IdempotencyKey: key})
	if e == nil {
		if prev.RequestHash != requestHash {
			return fault.CheckoutKeyConflict
		}
		attempt, e := store.GetFirstAttempt(ctx, GetFirstAttemptInput{OrderID: prev.ID})
		*result = Result{Replayed: true, OrderID: prev.ID, AttemptID: attempt}
		return e
	}
	if !errors.Is(e, value.Missing) {
		return e
	}
	stored, e := store.GetCheckoutQuote(ctx, GetCheckoutQuoteInput{QuoteID: b.QuoteID, UserID: b.Buyer, ShopID: shop})
	if errors.Is(e, value.Missing) {
		return fault.QuoteNotFound
	}
	if e != nil {
		return e
	}
	var old Quote
	if e = json.Unmarshal(stored.Snapshot, &old); e != nil {
		return e
	}
	if _, e = cartID(ctx, store, b.Buyer, shop); e != nil {
		return e
	}
	q, e := Calculate(ctx, store, b.Buyer, shop, old.Destination)
	if e != nil {
		return e
	}
	if !store.Now().Before(stored.ExpiresAt) || Fingerprint(q) != stored.Fingerprint {
		if e = Save(ctx, store, b.Buyer, &q); e != nil {
			return e
		}
		result.Replacement = &q
		return nil
	}
	gateway, e := store.Gateway(ctx, shop, b.PaymentMethod, q.Total)
	if e != nil {
		return e
	}
	orderID := store.NewID()
	created := store.Now().UTC()
	deadline := created.Add(15 * time.Minute)
	snap, _ := json.Marshal(q)
	buyer, _ := json.Marshal(map[string]any{"user_id": b.Buyer, "phone": q.Phone, "phone_sms_verified": true, "destination": q.Destination})
	e = store.CreateOrder(ctx, CreateOrderInput{OrderID: orderID, ShopID: shop, UserID: b.Buyer, IdempotencyKey: key, RequestHash: requestHash, QuoteID: b.QuoteID, BuyerSnapshot: buyer, QuoteSnapshot: snap, TotalIrr: q.Total, ShippingIrr: q.Shipping, CreatedAt: created, ExpiresAt: deadline})
	if e != nil {
		return e
	}
	if e = store.Capture(ctx, shop, orderID); e != nil {
		return e
	}
	for _, item := range q.Items {

		n, e := store.Reserve(ctx, shop, item.VariantID, item.Quantity)
		if e != nil {
			return e
		}
		if n != 1 {
			return fault.StockUnavailable
		}
		itemID := store.NewID()
		options, _ := json.Marshal(item.Options)
		if e = store.CreateOrderItem(ctx, CreateOrderItemInput{ItemID: itemID, ShopID: shop, OrderID: orderID, ProductID: item.ProductID, VariantID: item.VariantID, Quantity: item.Quantity, UnitPriceIrr: item.UnitPrice, Title: item.Title, Sku: item.SKU, Options: options}); e != nil {
			return e
		}
		if e = store.CreateReservation(ctx, CreateReservationInput{ReservationID: store.NewID(), ShopID: shop, ItemID: itemID, VariantID: item.VariantID, Quantity: item.Quantity, ExpiresAt: deadline}); e != nil {
			return e
		}
	}

	attempt, e := store.Attempt(ctx, shop, orderID, gateway, q.Total, "initial:"+key)
	if e != nil {
		return e
	}
	*result = Result{OrderID: orderID, AttemptID: attempt}
	return store.ExpireAt(ctx, orderID, deadline)
}
