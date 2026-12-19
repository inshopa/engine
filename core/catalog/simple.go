package catalog

import (
	"context"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

type Simple struct {
	PriceIRR       *int64 `json:"price_irr"`
	StockAvailable *int64 `json:"stock_available"`
}

func (in Simple) Valid() bool {
	return in.PriceIRR != nil && in.StockAvailable != nil && validVariantMoney(*in.PriceIRR, *in.StockAvailable)
}
func Convert(ctx context.Context, store SimpleStore, shop, product, key, requestHash, newDefault string, in Simple) (Created, error) {
	var out Product
	var variant Variant
	if !in.Valid() {
		return Created{}, fault.SimpleConversionValuesRequired
	}
	err := func() error {
		var e error
		catalogLockProductRow, catalogLockProductErr := store.LockProduct(ctx, LockProductInput{ShopID: shop, ProductID: product})
		if catalogLockProductErr == nil {
			out = productOf(LockProductRecord(catalogLockProductRow))
		}
		e = catalogLockProductErr
		if e != nil {
			return e
		}
		var previous, defaultID string
		catalogReadSimpleConversionRow, catalogReadSimpleConversionErr := store.ReadSimpleConversion(ctx, ReadSimpleConversionInput{ShopID: shop, ProductID: product, IdempotencyKey: key})
		if catalogReadSimpleConversionErr == nil {
			previous = catalogReadSimpleConversionRow.RequestHash
			defaultID = catalogReadSimpleConversionRow.DefaultVariantID
		}
		e = catalogReadSimpleConversionErr
		if e == nil {
			if previous != requestHash {
				return fault.RequestKeyConflict
			}
			catalogReadConvertedVariantRow, catalogReadConvertedVariantErr := store.ReadConvertedVariant(ctx, ReadConvertedVariantInput{ShopID: shop, ProductID: product, VariantID: defaultID})
			if catalogReadConvertedVariantErr == nil {
				variant = variantOf(LockVariantRecord(catalogReadConvertedVariantRow))
			}
			e = catalogReadConvertedVariantErr
			return e
		}
		if e != value.Missing {
			return e
		}
		// Payment release/reacquisition locks exact variants, ordered by ID too.
		if _, e = store.LockAllVariantIdentities(ctx, LockAllVariantIdentitiesInput{ShopID: shop, ProductID: product}); e != nil {
			return e
		}
		catalogReadDefaultVariantRow, catalogReadDefaultVariantErr := store.ReadDefaultVariant(ctx, ReadDefaultVariantInput{ShopID: shop, ProductID: product})
		if catalogReadDefaultVariantErr == nil {
			variant = variantOf(LockVariantRecord(catalogReadDefaultVariantRow))
		}
		e = catalogReadDefaultVariantErr
		if e == value.Missing {
			catalogCreateMissingDefaultRow, catalogCreateMissingDefaultErr := store.CreateMissingDefault(ctx, CreateMissingDefaultInput{VariantID: newDefault, ShopID: shop, ProductID: product})
			if catalogCreateMissingDefaultErr == nil {
				variant = variantOf(LockVariantRecord(catalogCreateMissingDefaultRow))
			}
			e = catalogCreateMissingDefaultErr
		}
		if e != nil {
			return e
		}
		if out.VariantMode == "choices" {
			if e = safeVariantStock(ctx, store, shop, variant.ID, *in.StockAvailable); e != nil {
				return e
			}
			if e = store.ArchiveChoiceVariants(ctx, ArchiveChoiceVariantsInput{ShopID: shop, ProductID: product}); e != nil {
				return e
			}
			catalogActivateDefaultVariantRow, catalogActivateDefaultVariantErr := store.ActivateDefaultVariant(ctx, ActivateDefaultVariantInput{PriceIrr: *in.PriceIRR, StockAvailable: *in.StockAvailable, ShopID: shop, VariantID: variant.ID})
			if catalogActivateDefaultVariantErr == nil {
				variant = variantOf(LockVariantRecord(catalogActivateDefaultVariantRow))
			}
			e = catalogActivateDefaultVariantErr
			if e != nil {
				return e
			}
			catalogSetSimpleModeRow, catalogSetSimpleModeErr := store.SetSimpleMode(ctx, SetSimpleModeInput{ShopID: shop, ProductID: product})
			if catalogSetSimpleModeErr == nil {
				out = productOf(LockProductRecord(catalogSetSimpleModeRow))
			}
			e = catalogSetSimpleModeErr
			if e != nil {
				return e
			}
			if e = store.Audit(ctx, "catalog.converted_to_simple", product, map[string]any{"variant_id": variant.ID, "price_irr": variant.PriceIRR, "stock_available": variant.StockAvailable}); e != nil {
				return e
			}
			if e = store.Changed(ctx, variant.ID); e != nil {
				return e
			}
		}
		// Already simple is a safe no-op. New keys must not overwrite stock either.
		e = store.RecordSimpleConversion(ctx, RecordSimpleConversionInput{ShopID: shop, ProductID: product, IdempotencyKey: key, RequestHash: requestHash, VariantID: variant.ID})
		return e

	}()
	return Created{out, variant}, err
}
