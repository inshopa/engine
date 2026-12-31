package contracttest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/value"
)

var instant = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Unused operations on the embedded ports deliberately panic. A read or a
// replay must not silently start calling additional persistence methods.
type shop struct {
	orders.Checkout
	saved                      orders.SaveQuoteInput
	receipt                    orders.CreateOrderInput
	seq, attempts, holds, jobs int
	price                      int64
}

func (*shop) Now() time.Time                                                 { return instant }
func (s *shop) NewID() string                                                { s.seq++; return fmt.Sprint(s.seq) }
func (*shop) Enabled(context.Context, string) error                          { return nil }
func (*shop) Open(context.Context, string) error                             { return nil }
func (*shop) City(string, string) bool                                       { return true }
func (*shop) Phone(context.Context, string) (string, error)                  { return "123", nil }
func (*shop) CreateCart(context.Context, orders.CreateCartInput) error       { return nil }
func (*shop) LockCart(context.Context, orders.LockCartInput) (string, error) { return "cart", nil }
func (*shop) GetCart(context.Context, orders.GetCartInput) (orders.GetCartRecord, error) {
	return orders.GetCartRecord{ID: "cart", Revision: 2}, nil
}
func (*shop) ReadShipping(context.Context, orders.ReadShippingInput) (orders.ReadShippingRecord, error) {
	return orders.ReadShippingRecord{OriginCity: "city", OriginProvince: "province", LocalFeeIrr: 5, OtherFeeIrr: 9}, nil
}
func (s *shop) ListQuoteItems(context.Context, orders.ListQuoteItemsInput) ([]orders.ListQuoteItemsRecord, error) {
	return []orders.ListQuoteItemsRecord{{VariantStatus: "active", ProductStatus: "published", Title: "book", ProductID: "p", VariantID: "v", StockAvailable: 2, Quantity: 2, PriceIrr: s.price}}, nil
}
func (*shop) Labels(context.Context, string, string, string) (map[string]string, error) {
	return map[string]string{"size": "A"}, nil
}
func (*shop) HasPaymentMethod(context.Context, string) (bool, error)       { return true, nil }
func (s *shop) SaveQuote(_ context.Context, v orders.SaveQuoteInput) error { s.saved = v; return nil }
func (s *shop) GetCheckoutQuote(context.Context, orders.GetCheckoutQuoteInput) (orders.GetCheckoutQuoteRecord, error) {
	return orders.GetCheckoutQuoteRecord{Snapshot: s.saved.Snapshot, ExpiresAt: s.saved.ExpiresAt, Fingerprint: s.saved.Fingerprint}, nil
}
func (s *shop) GetIdempotentOrder(context.Context, orders.GetIdempotentOrderInput) (orders.GetIdempotentOrderRecord, error) {
	if s.receipt.OrderID == "" {
		return orders.GetIdempotentOrderRecord{}, value.Missing
	}
	return orders.GetIdempotentOrderRecord{ID: s.receipt.OrderID, RequestHash: s.receipt.RequestHash}, nil
}
func (*shop) GetFirstAttempt(context.Context, orders.GetFirstAttemptInput) (string, error) {
	return "attempt", nil
}
func (*shop) Gateway(context.Context, string, string, int64) (string, error) { return "gateway", nil }
func (s *shop) CreateOrder(_ context.Context, in orders.CreateOrderInput) error {
	s.receipt = in
	return nil
}
func (*shop) CreateOrderItem(context.Context, orders.CreateOrderItemInput) error { return nil }
func (s *shop) CreateReservation(context.Context, orders.CreateReservationInput) error {
	s.holds++
	return nil
}
func (*shop) Reserve(context.Context, string, string, int64) (int64, error) { return 1, nil }
func (*shop) Capture(context.Context, string, string) error                 { return nil }
func (s *shop) Attempt(context.Context, string, string, string, int64, string) (string, error) {
	s.attempts++
	return "attempt", nil
}
func (s *shop) ExpireAt(context.Context, string, time.Time) error { s.jobs++; return nil }

func TestCheckoutRepriceAndReplay(t *testing.T) {
	ctx := context.Background()
	s := &shop{price: 10}
	d := orders.Destination{FullName: "Test Buyer", Address: "A long address", ProvinceID: "province", CityID: "city", PostalCode: "1234567890"}
	q, e := orders.Calculate(ctx, s, "user", "shop", d)
	if e != nil || q.Subtotal != 20 || q.Total != 25 || q.Shipping != 5 {
		t.Fatal(q, e)
	}
	if e = orders.Save(ctx, s, "user", &q); e != nil || q.ExpiresAt != instant.Add(10*time.Minute) {
		t.Fatal(e)
	}
	in := orders.Purchase{Buyer: "user", Shop: "shop", Key: "key", QuoteID: q.ID}
	s.price = 11
	place := func() (orders.Result, error) {
		return core.Run(ctx, func(_ context.Context, op func(*shop) error) error { return op(s) }, func(ctx context.Context, s *shop) (orders.Result, error) { return orders.Place(ctx, s, in) })
	}
	changed, e := place()
	if e != nil || changed.Replacement == nil || changed.Replacement.Total != 27 || s.receipt.OrderID != "" || s.attempts != 0 || s.holds != 0 {
		t.Fatal(changed, e)
	}
	in.QuoteID = changed.Replacement.ID
	first, e := place()
	if e != nil || first.OrderID == "" || first.Replayed || s.receipt.TotalIrr != 27 || s.receipt.ExpiresAt != instant.Add(15*time.Minute) {
		t.Fatal(first, e)
	}
	again, e := place()
	if e != nil || !again.Replayed || first.OrderID != again.OrderID || first.AttemptID != again.AttemptID || s.attempts != 1 || s.holds != 1 || s.jobs != 1 {
		t.Fatal(again, e)
	}
	in.PaymentMethod = "another"
	if _, e = place(); e != fault.CheckoutKeyConflict {
		t.Fatal(e)
	}
}

type history struct {
	orders.Reader
	status  string
	heldErr error
}

func (h history) Order(_ context.Context, s orders.Scope, id string) (orders.Details, error) {
	if s.Buyer != "" && s.Buyer != "owner" {
		return orders.Details{}, orders.ErrAccess
	}
	return orders.Details{Summary: orders.Summary{ID: id, ShopID: "s", Total: 125, Status: "pending", Expires: instant.Add(time.Second)}, Buyer: json.RawMessage(`{"phone":"private"}`), Snapshot: json.RawMessage(`{"address":"private"}`)}, nil
}
func (h history) Attempts(context.Context, string) ([]orders.Attempt, error) {
	return []orders.Attempt{{Status: h.status}}, nil
}
func (history) Charges(context.Context, string) ([]orders.Charge, error) { return nil, nil }
func (history) Items(context.Context, string) ([]orders.Item, error) {
	return []orders.Item{{UnitPrice: 120}}, nil
}
func (h history) Held(context.Context, string) (bool, error) { return true, h.heldErr }
func TestOrderScopeAndRetry(t *testing.T) {
	ctx := context.Background()
	h := history{status: "failed"}
	read := func(s orders.Scope) (orders.Details, error) {
		return orders.Get(ctx, h, s, "o", func() time.Time { return instant })
	}
	if _, err := orders.List(ctx, h, orders.Scope{}, 20, 0); err != orders.ErrAccess {
		t.Fatal(err)
	}
	for _, s := range []orders.Scope{{}, {Buyer: "other"}, {Shop: "other"}} {
		if _, e := read(s); e != orders.ErrAccess {
			t.Fatal(s, e)
		}
	}
	d, e := read(orders.Scope{Shop: "s"})
	if e != nil || string(d.Buyer) != "{}" || string(d.Snapshot) != "{}" || d.Retry || d.Items[0].UnitPrice != 120 || d.Total != 125 {
		t.Fatal(d, e)
	}
	buyer := orders.Scope{Buyer: "owner", Delivery: true}
	d, e = read(buyer)
	if e != nil || !d.Retry || string(d.Buyer) == "{}" {
		t.Fatal(d, e)
	}
	h.heldErr = errors.New("advisory read failed")
	if d, e = read(buyer); e != nil || d.Retry {
		t.Fatal(d, e)
	}
	h.status = "unknown"
	h.heldErr = nil
	if d, e = read(buyer); e != nil || !d.Checking || d.Retry {
		t.Fatal(d, e)
	}
}

type publicList struct{}

func (publicList) ListPublicProducts(context.Context, catalog.ListPublicProductsInput) ([]catalog.ListPublicProductsRecord, error) {
	return []catalog.ListPublicProductsRecord{{ShopID: "s", Status: "draft"}, {ShopID: "wrong", Status: "published"}, {ShopID: "s", Status: "published", DisplayPriceIrr: 35}}, nil
}
func TestCatalogPublicAndVariant(t *testing.T) {
	got, more, e := catalog.Public(context.Background(), publicList{}, catalog.ListPublicProductsInput{ShopID: "s", PageLimit: 4})
	if e != nil || more || len(got) != 1 || *got[0].DisplayPriceIRR != 35 {
		t.Fatal(got, e)
	}
	if catalog.Combination(map[string]string{"size": "2", "color": "1"}) != "color=1;size=2" {
		t.Fatal("unstable variant key")
	}
	in := catalog.Input{Title: " Book ", PriceIRR: 1}
	if e = in.Normalize(); e != nil || in.Title != "Book" || in.Status != "draft" {
		t.Fatal(in, e)
	}
	in.StockAvailable = -1
	if e = in.Normalize(); e != fault.InvalidProduct {
		t.Fatal(e)
	}
}
