package orders

import (
	"context"
	"errors"

	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

func cartID(ctx context.Context, store CartWriter, user, shop string) (string, error) {
	cid := store.NewID()
	e := store.CreateCart(ctx, CreateCartInput{CartID: cid, UserID: user, ShopID: shop})
	if e != nil {
		return "", e
	}
	return store.LockCart(ctx, LockCartInput{UserID: user, ShopID: shop})
}
func Mutate(ctx context.Context, store CartWriter, user, shop, variant string, quantity *int64) error {
	if user == "" || shop == "" {
		return ErrAccess
	}
	if quantity != nil && (*quantity < 0 || *quantity > 999) {
		return fault.InvalidQuantity
	}
	if quantity != nil && *quantity > 0 {
		if e := store.Open(ctx, shop); e != nil {
			return e
		}
	}
	cid, e := cartID(ctx, store, user, shop)
	if e != nil {
		return e
	}
	if quantity == nil {
		e = store.ClearCart(ctx, ClearCartInput{CartID: cid})
	} else if *quantity == 0 {
		e = store.RemoveCartItem(ctx, RemoveCartItemInput{CartID: cid, VariantID: variant})
	} else {
		prod, err := store.GetPurchasableVariantProduct(ctx, GetPurchasableVariantProductInput{VariantID: variant, ShopID: shop})
		e = err
		if errors.Is(e, value.Missing) {
			return fault.ProductVariantNotFound
		}
		if e != nil {
			return e
		}
		e = store.SetCartItem(ctx, SetCartItemInput{ShopID: shop, CartID: cid, ProductID: prod, VariantID: variant, Quantity: *quantity})
	}
	if e != nil {
		return e
	}
	return store.AdvanceCart(ctx, AdvanceCartInput{CartID: cid})

}

type CartItem struct {
	Variant   string                       `json:"variant_id"`
	Product   string                       `json:"product_id"`
	Quantity  int64                        `json:"quantity"`
	Price     int64                        `json:"unit_price_irr"`
	Stock     int64                        `json:"stock_available"`
	Title     string                       `json:"title"`
	Available bool                         `json:"available"`
	Values    []catalog.VariantOptionValue `json:"option_values"`
}
type Cart struct {
	Shop     string     `json:"shop_id"`
	Revision int64      `json:"revision"`
	Items    []CartItem `json:"items"`
}

func Carts(ctx context.Context, store CartReader, in ListCartsInput) ([]ListCartsRecord, error) {
	if in.UserID == "" {
		return nil, ErrAccess
	}
	return store.ListCarts(ctx, in)
}
func ReadCart(ctx context.Context, store CartReader, user, shop string) (Cart, error) {
	out := Cart{Shop: shop, Items: []CartItem{}}
	if user == "" || shop == "" {
		return Cart{}, ErrAccess
	}
	cart, e := store.GetCart(ctx, GetCartInput{UserID: user, ShopID: shop})
	if errors.Is(e, value.Missing) {
		return out, nil
	}
	if e != nil {
		return Cart{}, e
	}
	rows, e := store.ListCartItems(ctx, ListCartItemsInput{CartID: cart.ID})
	if e != nil {
		return Cart{}, e
	}
	values, e := store.Values(ctx, shop, cart.ID)
	if e != nil {
		return Cart{}, e
	}
	out.Revision = cart.Revision
	for _, row := range rows {
		v := values[row.VariantID]
		if v == nil {
			v = []catalog.VariantOptionValue{}
		}
		out.Items = append(out.Items, CartItem{Variant: row.VariantID, Product: row.ProductID, Title: row.Title, Quantity: row.Quantity, Price: row.PriceIrr, Stock: row.StockAvailable, Available: row.VariantStatus == "active" && row.ProductStatus == "published", Values: v})
	}
	return out, nil
}
