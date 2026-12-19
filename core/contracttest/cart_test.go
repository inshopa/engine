package contracttest

import (
	"context"
	"testing"

	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/value"
)

type basket struct {
	orders.CartWriter
	orders.CartReader
	line     orders.SetCartItemInput
	revision int64
}

func (*basket) NewID() string                                                  { return "cart" }
func (*basket) Open(context.Context, string) error                             { return nil }
func (*basket) CreateCart(context.Context, orders.CreateCartInput) error       { return nil }
func (*basket) LockCart(context.Context, orders.LockCartInput) (string, error) { return "cart", nil }
func (*basket) GetPurchasableVariantProduct(_ context.Context, in orders.GetPurchasableVariantProductInput) (string, error) {
	if in.ShopID != "s" || in.VariantID != "v" {
		return "", value.Missing
	}
	return "p", nil
}
func (b *basket) SetCartItem(_ context.Context, line orders.SetCartItemInput) error {
	b.line = line
	return nil
}
func (b *basket) AdvanceCart(context.Context, orders.AdvanceCartInput) error {
	b.revision++
	return nil
}
func (b *basket) GetCart(_ context.Context, in orders.GetCartInput) (orders.GetCartRecord, error) {
	if in.UserID != "owner" || in.ShopID != b.line.ShopID {
		return orders.GetCartRecord{}, value.Missing
	}
	return orders.GetCartRecord{ID: b.line.CartID, Revision: b.revision}, nil
}
func (b *basket) ListCartItems(context.Context, orders.ListCartItemsInput) ([]orders.ListCartItemsRecord, error) {
	return []orders.ListCartItemsRecord{{VariantID: b.line.VariantID, ProductID: b.line.ProductID, Quantity: b.line.Quantity, PriceIrr: 25, VariantStatus: "active", ProductStatus: "published"}}, nil
}
func (*basket) Values(context.Context, string, string) (map[string][]catalog.VariantOptionValue, error) {
	return nil, nil
}

func TestCartMutationAndVisibility(t *testing.T) {
	b := &basket{}
	ctx := context.Background()
	n := int64(2)
	if e := orders.Mutate(ctx, b, "owner", "s", "other", &n); e != fault.ProductVariantNotFound || b.revision != 0 {
		t.Fatal(e)
	}
	if e := orders.Mutate(ctx, b, "owner", "s", "v", &n); e != nil {
		t.Fatal(e)
	}
	cart, e := orders.ReadCart(ctx, b, "owner", "s")
	if e != nil || cart.Revision != 1 || len(cart.Items) != 1 {
		t.Fatal(cart, e)
	}
	item := cart.Items[0]
	if !item.Available || item.Price != 25 || item.Quantity != n || item.Values == nil {
		t.Fatal(item)
	}
	other, e := orders.ReadCart(ctx, b, "other", "s")
	if e != nil || other.Items == nil || len(other.Items) != 0 || other.Revision != 0 {
		t.Fatal(other, e)
	}
}
