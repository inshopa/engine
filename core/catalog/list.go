package catalog

import (
	"context"
)

type Cover struct {
	ID, Alt                 string
	Position, Width, Height int32
	Bytes                   int64
}
type Listing struct {
	Product
	PreviewPriceIRR, DisplayPriceIRR *int64
	PreviewPriceVaries, PriceVaries  bool
	StockAvailable, StockHeld        int64
	Cover                            Cover
}

func Public(ctx context.Context, store Visitor, in ListPublicProductsInput) ([]Listing, bool, error) {
	rows, err := store.ListPublicProducts(ctx, in)
	if err != nil {
		return nil, false, err
	}
	out := make([]Listing, 0, len(rows))
	for _, row := range rows {
		if row.ShopID != in.ShopID || row.Status != "published" {
			continue
		}
		product := Listing{
			Product: Product{
				ID: row.ID, ShopID: row.ShopID, Title: row.Title,
				Description: row.Description, Status: row.Status, VariantMode: row.VariantMode,
				CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, FeaturedWeight: row.FeaturedWeight,
			},
			PriceVaries: row.PriceVaries,
			Cover:       Cover{row.CoverID, row.CoverAlt, row.CoverPosition, row.CoverWidth, row.CoverHeight, row.CoverBytes},
		}
		if row.DisplayPriceIrr > 0 {
			product.DisplayPriceIRR = &row.DisplayPriceIrr
		}
		out = append(out, product)
	}
	limit := int(in.PageLimit) - 1
	if limit >= 0 && len(out) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}
func Owned(ctx context.Context, store Seller, in ListProductsInput) ([]Listing, error) {
	rows, err := store.ListProducts(ctx, in)
	if err != nil {
		return nil, err
	}
	out := make([]Listing, 0, len(rows))
	for _, row := range rows {
		if row.ShopID != in.ShopID {
			continue
		}
		item := Listing{
			Product: Product{
				ID: row.ID, ShopID: row.ShopID, Title: row.Title,
				Description: row.Description, Status: row.Status, VariantMode: row.VariantMode,
				CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
				SnappPayCategory: row.SnapppayCategory.String, SnappPayCommissionType: row.SnapppayCommissionType.Int32, FeaturedWeight: row.FeaturedWeight, DigipayBrand: row.DigipayBrand.String, DigipayProductType: row.DigipayProductType.Int16,
			},
			PriceVaries: row.PriceVaries, StockAvailable: row.StockAvailable, StockHeld: row.StockHeld,
			Cover: Cover{row.CoverID, row.CoverAlt, row.CoverPosition, row.CoverWidth, row.CoverHeight, row.CoverBytes},
		}
		if row.PreviewPriceIrr > 0 {
			item.PreviewPriceIRR = &row.PreviewPriceIrr
			item.PreviewPriceVaries = row.PreviewPriceVaries
		}
		if row.HasActive {
			item.DisplayPriceIRR = &row.DisplayPriceIrr
		}
		out = append(out, item)
	}
	return out, nil
}
