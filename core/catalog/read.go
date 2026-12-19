package catalog

import (
	"context"
	"errors"
	"strconv"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

func Options(ctx context.Context, store Reader, shopID, productID string) ([]ProductOption, error) {
	rows, err := store.ListProductOptions(ctx, ListProductOptionsInput{ShopID: shopID, ProductID: productID})
	if err != nil {
		return nil, err
	}
	out := []ProductOption{}
	for _, row := range rows {
		if len(out) == 0 || out[len(out)-1].ID != row.OptionID {
			out = append(out, ProductOption{ID: row.OptionID, Label: row.OptionLabel, Values: []OptionValue{}})
		}
		if row.ValueID.Valid {
			out[len(out)-1].Values = append(out[len(out)-1].Values, OptionValue{ID: row.ValueID.String, Label: row.ValueLabel.String})
		}
	}
	return out, nil
}

func Variants(ctx context.Context, store Reader, shopID, productID string, public bool) ([]Variant, error) {

	rows, err := store.ListProductVariants(ctx, ListProductVariantsInput{ShopID: shopID, ProductID: productID, Public: public})
	if err != nil {
		return nil, err
	}
	out := make([]Variant, 0, len(rows))
	for _, row := range rows {
		v := Variant{
			ID: row.ID, ProductID: row.ProductID, CombinationKey: row.CombinationKey,
			IsDefault: row.CombinationKey == "default", OptionValues: []VariantOptionValue{},
			PriceIRR: row.PriceIrr, StockAvailable: row.StockAvailable, Status: row.Status,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}
		if row.Sku.Valid {
			v.SKU = &row.Sku.String
		}
		out = append(out, v)
	}
	if err = Attach(ctx, store, shopID, productID, out); err != nil {
		return nil, err
	}
	if !public {
		held, err := store.ListShopHeldStock(ctx, ListShopHeldStockInput{ShopID: shopID})
		if err != nil {
			return nil, err
		}
		counts := map[string]int64{}
		for _, row := range held {
			qty, err := strconv.ParseInt(row.Quantity, 10, 64)
			if err != nil {
				return nil, err
			}
			counts[row.VariantID] = qty
		}
		for i := range out {
			qty := counts[out[i].ID]
			out[i].StockHeld = &qty
		}
	}
	return out, nil
}

func Labels(ctx context.Context, store Reader, shopID, productID, variantID string) (map[string]string, error) {
	rows, err := store.ListVariantLabels(ctx, ListVariantLabelsInput{
		ShopID: shopID, ProductID: productID, VariantID: variantID,
	})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, row := range rows {
		out[row.OptionLabel] = row.ValueLabel
	}
	return out, nil
}

func Attach(ctx context.Context, store Reader, shopID, productID string, variants []Variant) error {
	values, err := Values(ctx, store, shopID, productID, "")
	if err != nil {
		return err
	}
	for i := range variants {
		if value, ok := values[variants[i].ID]; ok {
			variants[i].OptionValues = value
		}
	}
	return nil
}

// cartID restricts the same batched mapping query to the buyer's cart.
func Values(ctx context.Context, store Reader, shopID, productID, cartID string) (map[string][]VariantOptionValue, error) {
	rows, err := store.ListVariantOptionValues(ctx, ListVariantOptionValuesInput{
		ShopID: shopID, ProductID: productID, CartID: cartID,
	})
	if err != nil {
		return nil, err
	}
	values := map[string][]VariantOptionValue{}
	for _, row := range rows {
		values[row.AVariantID] = append(values[row.AVariantID], VariantOptionValue{
			OptionID: row.OptionID, OptionLabel: row.OptionLabel, ValueID: row.ValueID, ValueLabel: row.ValueLabel,
		})
	}
	return values, nil
}

func ProductByID(ctx context.Context, store Reader, shop, id string, public bool) (Product, error) {
	row, e := store.GetProduct(ctx, GetProductInput{ShopID: shop, ProductID: id, Public: public})
	if e != nil && !errors.Is(e, value.Missing) {
		return Product{}, e
	}
	if e != nil || row.ShopID != shop || row.ID != id || public && row.Status != "published" {
		return Product{}, fault.ProductNotFound
	}
	p := productOf(LockProductRecord(row))
	if public {
		p.SnappPayCategory = ""
		p.SnappPayCommissionType = 0
	}
	return p, nil
}
func Details(ctx context.Context, store Reader, p Product, public bool) ([]Variant, []ProductOption, error) {
	v, e := Variants(ctx, store, p.ShopID, p.ID, public)
	if e != nil {
		return nil, nil, e
	}
	opts, e := Options(ctx, store, p.ShopID, p.ID)
	if e != nil {
		return nil, nil, e
	}
	if public && p.VariantMode == "simple" {
		opts = []ProductOption{}
	}
	return v, opts, nil
}
func VariantByID(ctx context.Context, store Reader, shop, product, id string) (Variant, map[string]string, error) {
	row, err := store.GetVariant(ctx, GetVariantInput{ShopID: shop, ProductID: product, VariantID: id})
	if errors.Is(err, value.Missing) {
		return Variant{}, nil, fault.VariantNotFound
	}
	if err != nil {
		return Variant{}, nil, err
	}
	v := variantOf(LockVariantRecord(row))
	labels, err := Labels(ctx, store, shop, product, id)
	if err != nil {
		return Variant{}, nil, err
	}
	heldText, err := store.GetVariantHeldStock(ctx, GetVariantHeldStockInput{ShopID: shop, VariantID: v.ID})
	if err != nil {
		return Variant{}, nil, err
	}
	held, err := strconv.ParseInt(heldText, 10, 64)
	if err != nil {
		return Variant{}, nil, err
	}
	v.StockHeld = &held
	variants := []Variant{v}
	if err = Attach(ctx, store, shop, v.ProductID, variants); err != nil {
		return Variant{}, nil, err
	}
	return variants[0], labels, nil
}
