package catalog

import (
	"context"
	"time"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

type VariantInput struct {
	SKU            *string           `json:"sku"`
	PriceIRR       int64             `json:"price_irr"`
	StockAvailable int64             `json:"stock_available"`
	Options        map[string]string `json:"options"`
}
type Change struct {
	SKU               *string   `json:"sku"`
	ClearSKU          bool      `json:"clear_sku"`
	PriceIRR          *int64    `json:"price_irr"`
	StockAvailable    *int64    `json:"stock_available"`
	Status            *string   `json:"status"`
	ExpectedUpdatedAt time.Time `json:"expected_updated_at"`
	ExpectedStock     *int64    `json:"expected_stock_available"`
}

func CreateVariant(ctx context.Context, store NewVariantStore, shopID, productID string, in VariantInput) (Variant, error) {
	var out Variant
	if !validVariantMoney(in.PriceIRR, in.StockAvailable) || !validSKU(in.SKU) || len(in.Options) > 5 {
		return out, fault.InvalidVariant
	}
	err := func() error {
		var mode string
		catalogLockVariantModeRow, catalogLockVariantModeErr := store.LockVariantMode(ctx, LockVariantModeInput{ShopID: shopID, ProductID: productID})
		if catalogLockVariantModeErr == nil {
			mode = catalogLockVariantModeRow
		}
		if e := catalogLockVariantModeErr; e != nil {
			return e
		}
		var count, optionCount int
		catalogReadVariantCountsRow, catalogReadVariantCountsErr := store.ReadVariantCounts(ctx, ReadVariantCountsInput{ShopID: shopID, ProductID: productID})
		if catalogReadVariantCountsErr == nil {
			count = int(catalogReadVariantCountsRow.VariantCount)
			optionCount = int(catalogReadVariantCountsRow.OptionCount)
		}
		if e := catalogReadVariantCountsErr; e != nil {
			return e
		}
		if count >= 1000 {
			return fault.VariantLimitReached
		}
		if optionCount != len(in.Options) {
			return fault.SelectionRequired
		}
		for oid, vid := range in.Options {
			var ok bool
			catalogOptionValueBelongsRow, catalogOptionValueBelongsErr := store.OptionValueBelongs(ctx, OptionValueBelongsInput{ShopID: shopID, ProductID: productID, OptionID: oid, ValueID: vid})
			if catalogOptionValueBelongsErr == nil {
				ok = catalogOptionValueBelongsRow
			}
			if e := catalogOptionValueBelongsErr; e != nil {
				return e
			}
			if !ok {
				return fault.ForeignCombinationValue
			}
		}
		if (mode == "simple") != (len(in.Options) == 0) {
			return variantModeError()
		}
		key := Combination(in.Options)
		var exists bool
		catalogCombinationExistsRow, catalogCombinationExistsErr := store.CombinationExists(ctx, CombinationExistsInput{ShopID: shopID, ProductID: productID, CombinationKey: key})
		if catalogCombinationExistsErr == nil {
			exists = catalogCombinationExistsRow
		}
		if e := catalogCombinationExistsErr; e != nil {
			return e
		}
		if exists {
			return fault.VariantCombinationExists
		}
		var e error
		catalogCreateChoiceVariantRow, catalogCreateChoiceVariantErr := store.CreateChoiceVariant(ctx, CreateChoiceVariantInput{VariantID: store.NewID(), ShopID: shopID, ProductID: productID, Sku: value.Text(in.SKU), CombinationKey: key, PriceIrr: in.PriceIRR, StockAvailable: in.StockAvailable})
		if catalogCreateChoiceVariantErr == nil {
			out = variantOf(LockVariantRecord(catalogCreateChoiceVariantRow))
		}
		e = catalogCreateChoiceVariantErr
		if e != nil {
			return e
		}
		for oid, vid := range in.Options {
			if e = store.AssignVariantValue(ctx, AssignVariantValueInput{ShopID: shopID, ProductID: productID, VariantID: out.ID, OptionID: oid, ValueID: vid}); e != nil {
				return e
			}
		}
		return nil

	}()
	return out, err
}
func EditVariant(ctx context.Context, store VariantEditStore, shopID, productID, variantID string, in Change) (Variant, error) {
	var out Variant
	if !validSKU(in.SKU) {
		return out, fault.InvalidVariantSKU
	}
	err := func() error {
		var mode string
		catalogLockVariantModeRow, catalogLockVariantModeErr := store.LockVariantMode(ctx, LockVariantModeInput{ShopID: shopID, ProductID: productID})
		if catalogLockVariantModeErr == nil {
			mode = catalogLockVariantModeRow
		}
		if e := catalogLockVariantModeErr; e != nil {
			return e
		}
		var e error
		catalogLockVariantRow, catalogLockVariantErr := store.LockVariant(ctx, LockVariantInput{ShopID: shopID, ProductID: productID, VariantID: variantID})
		if catalogLockVariantErr == nil {
			out = variantOf(LockVariantRecord(catalogLockVariantRow))
		}
		e = catalogLockVariantErr
		if e == value.Missing {
			return fault.VariantNotFound
		}
		if e != nil {
			return e
		}
		if in.StockAvailable != nil && (in.ExpectedUpdatedAt.IsZero() || in.ExpectedStock == nil || *in.ExpectedStock < 0) {
			return fault.VariantSnapshotRequired
		}
		if (in.StockAvailable != nil || !in.ExpectedUpdatedAt.IsZero()) && !variantEditMatches(out, in.ExpectedUpdatedAt, in.ExpectedStock) {
			return fault.VariantChanged
		}
		oldStock := out.StockAvailable
		if in.SKU != nil {
			out.SKU = in.SKU
		}
		if in.ClearSKU {
			out.SKU = nil
		}
		if in.PriceIRR != nil {
			out.PriceIRR = *in.PriceIRR
		}
		if in.StockAvailable != nil {
			out.StockAvailable = *in.StockAvailable
		}
		if in.Status != nil {
			out.Status = *in.Status
		}
		if !validVariantMoney(out.PriceIRR, out.StockAvailable) || (out.Status != "active" && out.Status != "archived") {
			return fault.InvalidVariantTerms
		}
		if in.StockAvailable != nil {
			if e = safeVariantStock(ctx, store, shopID, out.ID, out.StockAvailable); e != nil {
				return e
			}
		}
		if out.Status == "active" && ((mode == "simple") != out.IsDefault) {
			return variantModeError()
		}
		catalogUpdateVariantRow, catalogUpdateVariantErr := store.UpdateVariant(ctx, UpdateVariantInput{Sku: value.Text(out.SKU), PriceIrr: out.PriceIRR, StockAvailable: out.StockAvailable, Status: out.Status, ShopID: shopID, ProductID: productID, VariantID: out.ID})
		if catalogUpdateVariantErr == nil {
			out = variantOf(LockVariantRecord(catalogUpdateVariantRow))
		}
		e = catalogUpdateVariantErr
		if e != nil {
			return e
		}
		if oldStock != out.StockAvailable {
			if e = store.Changed(ctx, out.ID); e != nil {
				return e
			}
			return store.Audit(ctx, "catalog.stock_adjusted", out.ID, map[string]any{"old_available": oldStock, "new_available": out.StockAvailable})
		}
		return nil

	}()
	return out, err
}
func ArchiveVariant(ctx context.Context, store VariantArchiveStore, shopID, productID, variantID string) error {
	affected, e := store.ArchiveVariant(ctx, ArchiveVariantInput{ShopID: shopID, ProductID: productID, VariantID: variantID})
	if e != nil {
		return e
	}

	if affected != 1 {
		return fault.VariantNotFound
	}
	return nil
}
