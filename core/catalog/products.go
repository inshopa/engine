package catalog

import (
	"context"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

type Created struct {
	Product Product
	Variant Variant
}

func Create(ctx context.Context, store CreationStore, shopID, owner string, limit int, items []Input) (Created, error) {
	var out Product
	var variant Variant
	err := func() error {
		var sid string
		catalogLockOwnedShopRow, catalogLockOwnedShopErr := store.LockOwnedShop(ctx, LockOwnedShopInput{ShopID: shopID, UserID: owner})
		if catalogLockOwnedShopErr == nil {
			sid = catalogLockOwnedShopRow
		}
		if e := catalogLockOwnedShopErr; e != nil {
			return e
		}
		var count int
		catalogCountProductsRow, catalogCountProductsErr := store.CountProducts(ctx, CountProductsInput{ShopID: sid})
		if catalogCountProductsErr == nil {
			count = int(catalogCountProductsRow)
		}
		if e := catalogCountProductsErr; e != nil {
			return e
		}
		if limit > 0 && count+len(items) > limit {
			return fault.ProductLimitReached
		}
		for _, in := range items {
			if e := in.Normalize(); e != nil {
				return e
			}
			var e error
			catalogCreateProductRow, catalogCreateProductErr := store.CreateProduct(ctx, CreateProductInput{ProductID: store.NewID(), ShopID: sid, Title: in.Title, Description: in.Description, Content: in.Content, Status: in.Status, SnapppayCategory: value.String{String: in.SnappPayCategory, Valid: in.SnappPayCategory != ""}, SnapppayCommissionType: value.Int32{Int32: in.SnappPayCommissionType, Valid: in.SnappPayCommissionType != 0}, DigipayBrand: value.String{String: in.DigipayBrand, Valid: in.DigipayBrand != ""}, DigipayProductType: value.Int16{Int16: in.DigipayProductType, Valid: in.DigipayProductType != 0}, FeaturedWeight: in.FeaturedWeight})
			if catalogCreateProductErr == nil {
				out = productOf(LockProductRecord(catalogCreateProductRow))
			}
			e = catalogCreateProductErr
			if e != nil {
				return e
			}
			catalogCreateSimpleVariantRow, catalogCreateSimpleVariantErr := store.CreateSimpleVariant(ctx, CreateSimpleVariantInput{VariantID: store.NewID(), ShopID: sid, ProductID: out.ID, Sku: value.Text(in.SKU), PriceIrr: in.PriceIRR, StockAvailable: in.StockAvailable})
			if catalogCreateSimpleVariantErr == nil {
				variant = variantOf(LockVariantRecord(catalogCreateSimpleVariantRow))
			}
			e = catalogCreateSimpleVariantErr
			if e != nil {
				return e
			}
		}
		return nil

	}()
	return Created{out, variant}, err
}
func Edit(ctx context.Context, store EditingStore, shopID, productID string, in Patch) (Product, error) {
	var out Product
	err := func() error {
		var e error
		catalogLockProductRow, catalogLockProductErr := store.LockProduct(ctx, LockProductInput{ShopID: shopID, ProductID: productID})
		if catalogLockProductErr == nil {
			out = productOf(LockProductRecord(catalogLockProductRow))
		}
		e = catalogLockProductErr
		if e != nil {
			return e
		}
		if err := in.Apply(&out); err != nil {
			return err
		}
		if len([]rune(out.SnappPayCategory)) > 200 || out.SnappPayCommissionType < 0 || out.DigipayProductType < 0 || out.DigipayProductType > 4 || !validProduct(out.Title, out.Description, out.Content, out.Status) || out.FeaturedWeight < 0 || out.FeaturedWeight > 100 {
			return fault.InvalidProduct
		}
		if out.Status == "published" {
			var has bool
			catalogHasActiveVariantRow, catalogHasActiveVariantErr := store.HasActiveVariant(ctx, HasActiveVariantInput{ShopID: out.ShopID, ProductID: out.ID, VariantMode: out.VariantMode})
			if catalogHasActiveVariantErr == nil {
				has = catalogHasActiveVariantRow
			}
			if e = catalogHasActiveVariantErr; e != nil {
				return e
			}
			if !has {
				return fault.NoActiveVariant
			}
		}
		catalogUpdateProductRow, catalogUpdateProductErr := store.UpdateProduct(ctx, UpdateProductInput{SeoTitle: out.SEOTitle, SeoDescription: out.SEODescription, Title: out.Title, Description: out.Description, Content: out.Content, Status: out.Status, ShopID: out.ShopID, ProductID: out.ID, SnapppayCategory: value.String{String: out.SnappPayCategory, Valid: out.SnappPayCategory != ""}, SnapppayCommissionType: value.Int32{Int32: out.SnappPayCommissionType, Valid: out.SnappPayCommissionType != 0}, DigipayBrand: value.String{String: out.DigipayBrand, Valid: out.DigipayBrand != ""}, DigipayProductType: value.Int16{Int16: out.DigipayProductType, Valid: out.DigipayProductType != 0}, FeaturedWeight: out.FeaturedWeight})
		if catalogUpdateProductErr == nil {
			out = productOf(LockProductRecord(catalogUpdateProductRow))
		}
		e = catalogUpdateProductErr
		return e

	}()
	return out, err
}
func Archive(ctx context.Context, store ArchivingStore, shopID, productID string) error {
	e := store.ArchiveProduct(ctx, ArchiveProductInput{ShopID: shopID, ProductID: productID})
	return e
}
