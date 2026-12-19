package catalog

import (
	"context"
	"regexp"
	"sort"
	"time"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

var validID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func bulkCatalogInvalid() error {
	return fault.InvalidBulkEdit
}
func bulkCatalogConflict() error {
	return fault.BulkEditChanged
}

// Checkout changes available stock without updating the catalogue timestamp.
// Absolute replacements must compare both facts from the editor's snapshot.
func variantEditMatches(current Variant, updatedAt time.Time, stock *int64) bool {
	return current.UpdatedAt.Equal(updatedAt) && (stock == nil || current.StockAvailable == *stock)
}

func (in BulkEdit) Validate() error {
	if len(in.Products)+len(in.Variants) == 0 || len(in.Products) > 24 || len(in.Variants) > 200 {
		return bulkCatalogInvalid()
	}
	seen := map[string]bool{}
	parents := map[string]bool{}
	for _, p := range in.Products {
		if !validID.MatchString(p.ID) || p.UpdatedAt.IsZero() || seen[p.ID] || p.Status == nil || (*p.Status != "draft" && *p.Status != "published" && *p.Status != "archived") {
			return bulkCatalogInvalid()
		}
		seen[p.ID] = true
		parents[p.ID] = true
	}
	seen = map[string]bool{}
	for _, v := range in.Variants {
		if !validID.MatchString(v.ID) || !validID.MatchString(v.ProductID) || v.UpdatedAt.IsZero() || seen[v.ID] || (v.Price == nil && v.Stock == nil) {
			return bulkCatalogInvalid()
		}
		if v.Price != nil && !validVariantMoney(*v.Price, 0) {
			return bulkCatalogInvalid()
		}
		if v.Stock != nil && (*v.Stock < 0 || v.ExpectedStock == nil || *v.ExpectedStock < 0) {
			return bulkCatalogInvalid()
		}
		seen[v.ID] = true
		parents[v.ProductID] = true
	}
	if len(parents) > 24 {
		return bulkCatalogInvalid()
	}
	return nil
}

// One bounded transaction applies the entire edit or none of it. Expected stock
// is checked independently of updated_at: checkout can change inventory while
// the seller's editor remains open. Holds and reservation records are untouched.

func ApplyBulk(ctx context.Context, store BulkStore, shop string, in BulkEdit) error {
	if err := in.Validate(); err != nil {
		return err
	}
	sort.Slice(in.Products, func(i, j int) bool { return in.Products[i].ID < in.Products[j].ID })
	sort.Slice(in.Variants, func(i, j int) bool { return in.Variants[i].ID < in.Variants[j].ID })
	productIDs := map[string]bool{}
	for _, v := range in.Products {
		productIDs[v.ID] = true
	}
	for _, v := range in.Variants {
		productIDs[v.ProductID] = true
	}
	ids := make([]string, 0, len(productIDs))
	for v := range productIDs {
		ids = append(ids, v)
	}
	sort.Strings(ids)
	products := map[string]Product{}
	for _, pid := range ids {
		catalogLockProductRow, e := store.LockProduct(ctx, LockProductInput{ShopID: shop, ProductID: pid})
		v := productOf(LockProductRecord(catalogLockProductRow))
		if e == value.Missing {
			return fault.ProductNotFound
		}
		if e != nil {
			return e
		}
		products[pid] = v
	}
	for _, edit := range in.Products {
		current := products[edit.ID]
		if !current.UpdatedAt.Equal(edit.UpdatedAt) {
			return bulkCatalogConflict()
		}
		if *edit.Status == "published" {
			var has bool
			catalogHasActiveVariantRow, catalogHasActiveVariantErr := store.HasActiveVariant(ctx, HasActiveVariantInput{ShopID: shop, ProductID: edit.ID, VariantMode: current.VariantMode})
			if catalogHasActiveVariantErr == nil {
				has = catalogHasActiveVariantRow
			}
			if e := catalogHasActiveVariantErr; e != nil {
				return e
			}
			if !has {
				return fault.NoActiveVariant
			}
		}
		if e := store.SetProductStatus(ctx, SetProductStatusInput{Status: *edit.Status, ShopID: shop, ProductID: edit.ID}); e != nil {
			return e
		}
	}
	for _, edit := range in.Variants {
		catalogLockVariantRow, e := store.LockVariant(ctx, LockVariantInput{ShopID: shop, ProductID: edit.ProductID, VariantID: edit.ID})
		v := variantOf(LockVariantRecord(catalogLockVariantRow))
		if e == value.Missing {
			return fault.VariantNotFound
		}
		if e != nil {
			return e
		}
		var expectedStock *int64
		if edit.Stock != nil {
			expectedStock = edit.ExpectedStock
		}
		if !variantEditMatches(v, edit.UpdatedAt, expectedStock) {
			return bulkCatalogConflict()
		}
		if v.Status != "active" || ((products[edit.ProductID].VariantMode == "simple") != v.IsDefault) {
			return variantModeError()
		}
		oldStock := v.StockAvailable
		if edit.Price != nil {
			v.PriceIRR = *edit.Price
		}
		if edit.Stock != nil {
			v.StockAvailable = *edit.Stock
			if e = safeVariantStock(ctx, store, shop, v.ID, v.StockAvailable); e != nil {
				return e
			}
		}
		n, e := store.BulkSetVariantStock(ctx, BulkSetVariantStockInput{PriceIrr: v.PriceIRR, StockAvailable: v.StockAvailable, ShopID: shop, ProductID: v.ProductID, VariantID: v.ID})
		if e != nil {
			return e
		}
		if n != 0 {
			if e = store.Changed(ctx, v.ID); e != nil {
				return e
			}
		}
		if oldStock != v.StockAvailable {
			if e = store.Audit(ctx, "catalog.stock_adjusted", v.ID, map[string]any{"old_available": oldStock, "new_available": v.StockAvailable, "source": "bulk_edit"}); e != nil {
				return e
			}
		}
	}
	return store.Audit(ctx, "catalog.bulk_edited", shop, map[string]any{"products": len(in.Products), "variants": len(in.Variants)})
}
