package orders

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

var postalPattern = regexp.MustCompile(`^[0-9]{10}$`)

func Digest(raw string) string { h := sha256.Sum256([]byte(raw)); return hex.EncodeToString(h[:]) }
func Calculate(ctx context.Context, store Pricing, user, shop string, d Destination) (Quote, error) {
	out := Quote{ShopID: shop, Destination: d, Currency: "IRR", Items: []QuoteItem{}}
	if len(strings.TrimSpace(d.FullName)) < 3 || len(d.FullName) > 200 || len(strings.TrimSpace(d.Address)) < 10 || len(d.Address) > 2000 || !postalPattern.MatchString(d.PostalCode) || !store.City(d.ProvinceID, d.CityID) {
		return out, fault.InvalidDestination
	}
	if e := store.Open(ctx, shop); e != nil {
		return out, e
	}
	phone, err := store.Phone(ctx, user)
	if err != nil {
		return out, err
	}
	out.Phone = phone
	cart, e := store.GetCart(ctx, GetCartInput{UserID: user, ShopID: shop})
	if e != nil {
		if errors.Is(e, value.Missing) {
			return out, fault.EmptyCart
		}
		return out, e
	}
	out.Revision = cart.Revision
	shipping, e := store.ReadShipping(ctx, ReadShippingInput{ShopID: shop})
	if errors.Is(e, value.Missing) {
		return out, fault.ShippingNotReady
	}
	if e != nil {
		return out, e
	}
	out.OriginProvince, out.OriginCity = shipping.OriginProvince, shipping.OriginCity
	// The old local fixture included a county as a city. Preserve financial
	// history but require an explicit valid origin before accepting new orders.
	if !store.City(out.OriginProvince, out.OriginCity) {
		return out, fault.ShippingNotReady
	}
	if d.ProvinceID == out.OriginProvince && d.CityID == out.OriginCity {
		out.Shipping = shipping.LocalFeeIrr
	} else {
		if shipping.Coverage == "local" {
			return out, fault.DestinationUnsupported
		}
		out.Shipping = shipping.OtherFeeIrr
	}
	rows, e := store.ListQuoteItems(ctx, ListQuoteItemsInput{CartID: cart.ID})
	if e != nil {
		return out, e
	}
	for _, row := range rows {
		item := QuoteItem{
			ProductID: row.ProductID, VariantID: row.VariantID, Quantity: row.Quantity,
			UnitPrice: row.PriceIrr, Title: row.Title, SKU: row.Sku,
		}
		if row.VariantStatus != "active" || row.ProductStatus != "published" || row.StockAvailable < item.Quantity {
			return out, fault.StockUnavailable
		}
		if item.UnitPrice <= 0 || item.UnitPrice > 1_000_000_000_000 || item.Quantity > 999 {
			return out, fault.InvalidPrice
		}
		out.Subtotal += item.UnitPrice * item.Quantity
		out.Items = append(out.Items, item)
	}
	if len(out.Items) == 0 {
		return out, fault.EmptyCart
	}
	if len(out.Items) > 100 {
		return out, fault.CartLimit
	}
	for i := range out.Items {
		item := &out.Items[i]
		item.Options, e = store.Labels(ctx, shop, item.ProductID, item.VariantID)
		if e != nil {
			return out, e
		}
	}
	out.Total = out.Subtotal + out.Shipping
	return out, nil
}
func Fingerprint(q Quote) string {
	q.ID = ""
	q.ExpiresAt = time.Time{}
	b, _ := json.Marshal(q)
	return Digest(string(b))
}
func Save(ctx context.Context, store QuoteWriter, user string, q *Quote) error {
	available, err := store.HasPaymentMethod(ctx, q.ShopID)
	if err != nil {
		return err
	}
	if !available {
		return fault.GatewayNotReady
	}
	q.ID = store.NewID()
	q.ExpiresAt = store.Now().UTC().Add(10 * time.Minute)
	b, e := json.Marshal(q)
	if e != nil {
		return e
	}
	e = store.SaveQuote(ctx, SaveQuoteInput{QuoteID: q.ID, UserID: user, ShopID: q.ShopID, Fingerprint: Fingerprint(*q), Snapshot: b, ExpiresAt: q.ExpiresAt})
	return e
}
