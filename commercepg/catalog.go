package commercepg

import (
	"context"
	"database/sql"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/producttext"
	"inshopa.ir/engine/core/value"
)

func (s Store) ActivateDefaultVariant(ctx context.Context, in catalog.ActivateDefaultVariantInput) (catalog.ActivateDefaultVariantRecord, error) {
	v, err := s.q.CatalogActivateDefaultVariant(ctx, dbquery.CatalogActivateDefaultVariantParams(in))
	return catalog.ActivateDefaultVariantRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) ArchiveChoiceVariants(ctx context.Context, in catalog.ArchiveChoiceVariantsInput) error {
	return s.q.CatalogArchiveChoiceVariants(ctx, dbquery.CatalogArchiveChoiceVariantsParams(in))
}

func (s Store) ArchiveDefaultVariant(ctx context.Context, in catalog.ArchiveDefaultVariantInput) error {
	return s.q.CatalogArchiveDefaultVariant(ctx, dbquery.CatalogArchiveDefaultVariantParams(in))
}

func (s Store) ArchiveProduct(ctx context.Context, in catalog.ArchiveProductInput) error {
	return s.q.CatalogArchiveProduct(ctx, dbquery.CatalogArchiveProductParams(in))
}

func (s Store) ArchiveVariant(ctx context.Context, in catalog.ArchiveVariantInput) (int64, error) {
	v, err := s.q.CatalogArchiveVariant(ctx, dbquery.CatalogArchiveVariantParams(in))
	return v, missing(err)
}

func (s Store) AssignVariantValue(ctx context.Context, in catalog.AssignVariantValueInput) error {
	return s.q.CatalogAssignVariantValue(ctx, dbquery.CatalogAssignVariantValueParams(in))
}

func (s Store) BulkSetVariantStock(ctx context.Context, in catalog.BulkSetVariantStockInput) (int64, error) {
	v, err := s.q.CatalogBulkSetVariantStock(ctx, dbquery.CatalogBulkSetVariantStockParams(in))
	return v, missing(err)
}

func (s Store) CombinationExists(ctx context.Context, in catalog.CombinationExistsInput) (bool, error) {
	v, err := s.q.CatalogCombinationExists(ctx, dbquery.CatalogCombinationExistsParams(in))
	return v, missing(err)
}

func (s Store) CountOptionValues(ctx context.Context, in catalog.CountOptionValuesInput) (int64, error) {
	v, err := s.q.CatalogCountOptionValues(ctx, dbquery.CatalogCountOptionValuesParams(in))
	return v, missing(err)
}

func (s Store) CountProducts(ctx context.Context, in catalog.CountProductsInput) (int64, error) {
	v, err := s.q.CatalogCountProducts(ctx, dbquery.CatalogCountProductsParams(in))
	return v, missing(err)
}

func (s Store) CreateChoiceVariant(ctx context.Context, in catalog.CreateChoiceVariantInput) (catalog.CreateChoiceVariantRecord, error) {
	v, err := s.q.CatalogCreateChoiceVariant(ctx, dbquery.CatalogCreateChoiceVariantParams{
		VariantID:      in.VariantID,
		ShopID:         in.ShopID,
		ProductID:      in.ProductID,
		Sku:            sql.NullString(in.Sku),
		CombinationKey: in.CombinationKey,
		PriceIrr:       in.PriceIrr,
		StockAvailable: in.StockAvailable,
	})
	return catalog.CreateChoiceVariantRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) CreateMissingDefault(ctx context.Context, in catalog.CreateMissingDefaultInput) (catalog.CreateMissingDefaultRecord, error) {
	v, err := s.q.CatalogCreateMissingDefault(ctx, dbquery.CatalogCreateMissingDefaultParams(in))
	return catalog.CreateMissingDefaultRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) CreateOption(ctx context.Context, in catalog.CreateOptionInput) error {
	return s.q.CatalogCreateOption(ctx, dbquery.CatalogCreateOptionParams(in))
}

func (s Store) CreateOptionValue(ctx context.Context, in catalog.CreateOptionValueInput) error {
	return s.q.CatalogCreateOptionValue(ctx, dbquery.CatalogCreateOptionValueParams(in))
}

func (s Store) CreateProduct(ctx context.Context, in catalog.CreateProductInput) (catalog.CreateProductRecord, error) {
	v, err := s.q.CatalogCreateProduct(ctx, dbquery.CatalogCreateProductParams{
		ProductID:              in.ProductID,
		ShopID:                 in.ShopID,
		Title:                  in.Title,
		Description:            in.Description,
		Content:                in.Content,
		Status:                 in.Status,
		FeaturedWeight:         in.FeaturedWeight,
		DigipayBrand:           sql.NullString(in.DigipayBrand),
		DigipayProductType:     sql.NullInt16(in.DigipayProductType),
		SnapppayCategory:       sql.NullString(in.SnapppayCategory),
		SnapppayCommissionType: sql.NullInt32(in.SnapppayCommissionType),
	})
	return catalog.CreateProductRecord{
		ID:                     v.ID,
		ShopID:                 v.ShopID,
		Title:                  v.Title,
		Description:            v.Description,
		Content:                v.Content,
		Status:                 v.Status,
		VariantMode:            v.VariantMode,
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
		FeaturedWeight:         v.FeaturedWeight,
		DigipayBrand:           value.String(v.DigipayBrand),
		DigipayProductType:     value.Int16(v.DigipayProductType),
		SnapppayCategory:       value.String(v.SnapppayCategory),
		SnapppayCommissionType: value.Int32(v.SnapppayCommissionType),
		SeoTitle:               v.SeoTitle,
		SeoDescription:         v.SeoDescription,
	}, missing(err)
}

func (s Store) CreateSimpleVariant(ctx context.Context, in catalog.CreateSimpleVariantInput) (catalog.CreateSimpleVariantRecord, error) {
	v, err := s.q.CatalogCreateSimpleVariant(ctx, dbquery.CatalogCreateSimpleVariantParams{
		VariantID:      in.VariantID,
		ShopID:         in.ShopID,
		ProductID:      in.ProductID,
		Sku:            sql.NullString(in.Sku),
		PriceIrr:       in.PriceIrr,
		StockAvailable: in.StockAvailable,
	})
	return catalog.CreateSimpleVariantRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) DraftWithoutVariants(ctx context.Context, in catalog.DraftWithoutVariantsInput) error {
	return s.q.CatalogDraftWithoutVariants(ctx, dbquery.CatalogDraftWithoutVariantsParams(in))
}

func (s Store) HasActiveVariant(ctx context.Context, in catalog.HasActiveVariantInput) (bool, error) {
	v, err := s.q.CatalogHasActiveVariant(ctx, dbquery.CatalogHasActiveVariantParams(in))
	return v, missing(err)
}

func (s Store) LockAllVariantIdentities(ctx context.Context, in catalog.LockAllVariantIdentitiesInput) ([]string, error) {
	rows, err := s.q.CatalogLockAllVariantIdentities(ctx, dbquery.CatalogLockAllVariantIdentitiesParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, v := range rows {
		out = append(out, v)
	}
	return out, nil
}

func (s Store) LockProduct(ctx context.Context, in catalog.LockProductInput) (catalog.LockProductRecord, error) {
	v, err := s.q.CatalogLockProduct(ctx, dbquery.CatalogLockProductParams(in))
	return catalog.LockProductRecord{
		ID:                     v.ID,
		ShopID:                 v.ShopID,
		Title:                  v.Title,
		Description:            v.Description,
		Content:                v.Content,
		Status:                 v.Status,
		VariantMode:            v.VariantMode,
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
		FeaturedWeight:         v.FeaturedWeight,
		DigipayBrand:           value.String(v.DigipayBrand),
		DigipayProductType:     value.Int16(v.DigipayProductType),
		SnapppayCategory:       value.String(v.SnapppayCategory),
		SnapppayCommissionType: value.Int32(v.SnapppayCommissionType),
		SeoTitle:               v.SeoTitle,
		SeoDescription:         v.SeoDescription,
	}, missing(err)
}

func (s Store) LockProductIdentity(ctx context.Context, in catalog.LockProductIdentityInput) (string, error) {
	v, err := s.q.CatalogLockProductIdentity(ctx, dbquery.CatalogLockProductIdentityParams(in))
	return v, missing(err)
}

func (s Store) LockVariant(ctx context.Context, in catalog.LockVariantInput) (catalog.LockVariantRecord, error) {
	v, err := s.q.CatalogLockVariant(ctx, dbquery.CatalogLockVariantParams(in))
	return catalog.LockVariantRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) LockVariantMode(ctx context.Context, in catalog.LockVariantModeInput) (string, error) {
	v, err := s.q.CatalogLockVariantMode(ctx, dbquery.CatalogLockVariantModeParams(in))
	return v, missing(err)
}

func (s Store) OptionValueBelongs(ctx context.Context, in catalog.OptionValueBelongsInput) (bool, error) {
	v, err := s.q.CatalogOptionValueBelongs(ctx, dbquery.CatalogOptionValueBelongsParams(in))
	return v, missing(err)
}

func (s Store) ReadConvertedVariant(ctx context.Context, in catalog.ReadConvertedVariantInput) (catalog.ReadConvertedVariantRecord, error) {
	v, err := s.q.CatalogReadConvertedVariant(ctx, dbquery.CatalogReadConvertedVariantParams(in))
	return catalog.ReadConvertedVariantRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) ReadDefaultVariant(ctx context.Context, in catalog.ReadDefaultVariantInput) (catalog.ReadDefaultVariantRecord, error) {
	v, err := s.q.CatalogReadDefaultVariant(ctx, dbquery.CatalogReadDefaultVariantParams(in))
	return catalog.ReadDefaultVariantRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) ReadOptionCounts(ctx context.Context, in catalog.ReadOptionCountsInput) (catalog.ReadOptionCountsRecord, error) {
	v, err := s.q.CatalogReadOptionCounts(ctx, dbquery.CatalogReadOptionCountsParams(in))
	return catalog.ReadOptionCountsRecord(v), missing(err)
}

func (s Store) ReadSimpleConversion(ctx context.Context, in catalog.ReadSimpleConversionInput) (catalog.ReadSimpleConversionRecord, error) {
	v, err := s.q.CatalogReadSimpleConversion(ctx, dbquery.CatalogReadSimpleConversionParams(in))
	return catalog.ReadSimpleConversionRecord(v), missing(err)
}

func (s Store) ReadVariantCounts(ctx context.Context, in catalog.ReadVariantCountsInput) (catalog.ReadVariantCountsRecord, error) {
	v, err := s.q.CatalogReadVariantCounts(ctx, dbquery.CatalogReadVariantCountsParams(in))
	return catalog.ReadVariantCountsRecord(v), missing(err)
}

func (s Store) RecordSimpleConversion(ctx context.Context, in catalog.RecordSimpleConversionInput) error {
	return s.q.CatalogRecordSimpleConversion(ctx, dbquery.CatalogRecordSimpleConversionParams(in))
}

func (s Store) RenameOption(ctx context.Context, in catalog.RenameOptionInput) (int64, error) {
	v, err := s.q.CatalogRenameOption(ctx, dbquery.CatalogRenameOptionParams(in))
	return v, missing(err)
}

func (s Store) RenameOptionValue(ctx context.Context, in catalog.RenameOptionValueInput) (int64, error) {
	v, err := s.q.CatalogRenameOptionValue(ctx, dbquery.CatalogRenameOptionValueParams(in))
	return v, missing(err)
}

func (s Store) SetChoicesMode(ctx context.Context, in catalog.SetChoicesModeInput) error {
	return s.q.CatalogSetChoicesMode(ctx, dbquery.CatalogSetChoicesModeParams(in))
}

func (s Store) SetProductStatus(ctx context.Context, in catalog.SetProductStatusInput) error {
	return s.q.CatalogSetProductStatus(ctx, dbquery.CatalogSetProductStatusParams(in))
}

func (s Store) SetSimpleMode(ctx context.Context, in catalog.SetSimpleModeInput) (catalog.SetSimpleModeRecord, error) {
	v, err := s.q.CatalogSetSimpleMode(ctx, dbquery.CatalogSetSimpleModeParams(in))
	return catalog.SetSimpleModeRecord{
		ID:                     v.ID,
		ShopID:                 v.ShopID,
		Title:                  v.Title,
		Description:            v.Description,
		Content:                v.Content,
		Status:                 v.Status,
		VariantMode:            v.VariantMode,
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
		FeaturedWeight:         v.FeaturedWeight,
		DigipayBrand:           value.String(v.DigipayBrand),
		DigipayProductType:     value.Int16(v.DigipayProductType),
		SnapppayCategory:       value.String(v.SnapppayCategory),
		SnapppayCommissionType: value.Int32(v.SnapppayCommissionType),
		SeoTitle:               v.SeoTitle,
		SeoDescription:         v.SeoDescription,
	}, missing(err)
}

func (s Store) StockWithinCapacity(ctx context.Context, in catalog.StockWithinCapacityInput) (bool, error) {
	v, err := s.q.CatalogStockWithinCapacity(ctx, dbquery.CatalogStockWithinCapacityParams(in))
	return v, missing(err)
}

func (s Store) UpdateProduct(ctx context.Context, in catalog.UpdateProductInput) (catalog.UpdateProductRecord, error) {
	v, err := s.q.CatalogUpdateProduct(ctx, dbquery.CatalogUpdateProductParams{
		SeoTitle:               in.SeoTitle,
		SeoDescription:         in.SeoDescription,
		Title:                  in.Title,
		Description:            in.Description,
		Content:                in.Content,
		Status:                 in.Status,
		DigipayBrand:           sql.NullString(in.DigipayBrand),
		DigipayProductType:     sql.NullInt16(in.DigipayProductType),
		SnapppayCategory:       sql.NullString(in.SnapppayCategory),
		SnapppayCommissionType: sql.NullInt32(in.SnapppayCommissionType),
		FeaturedWeight:         in.FeaturedWeight,
		ShopID:                 in.ShopID,
		ProductID:              in.ProductID,
	})
	return catalog.UpdateProductRecord{
		ID:                     v.ID,
		ShopID:                 v.ShopID,
		Title:                  v.Title,
		Description:            v.Description,
		Content:                v.Content,
		Status:                 v.Status,
		VariantMode:            v.VariantMode,
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
		FeaturedWeight:         v.FeaturedWeight,
		DigipayBrand:           value.String(v.DigipayBrand),
		DigipayProductType:     value.Int16(v.DigipayProductType),
		SnapppayCategory:       value.String(v.SnapppayCategory),
		SnapppayCommissionType: value.Int32(v.SnapppayCommissionType),
		SeoTitle:               v.SeoTitle,
		SeoDescription:         v.SeoDescription,
	}, missing(err)
}

func (s Store) UpdateVariant(ctx context.Context, in catalog.UpdateVariantInput) (catalog.UpdateVariantRecord, error) {
	v, err := s.q.CatalogUpdateVariant(ctx, dbquery.CatalogUpdateVariantParams{
		Sku:            sql.NullString(in.Sku),
		PriceIrr:       in.PriceIrr,
		StockAvailable: in.StockAvailable,
		Status:         in.Status,
		ShopID:         in.ShopID,
		ProductID:      in.ProductID,
		VariantID:      in.VariantID,
	})
	return catalog.UpdateVariantRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) GetProduct(ctx context.Context, in catalog.GetProductInput) (catalog.GetProductRecord, error) {
	v, err := s.q.GetProduct(ctx, dbquery.GetProductParams(in))
	return catalog.GetProductRecord{
		ID:                     v.ID,
		ShopID:                 v.ShopID,
		Title:                  v.Title,
		Description:            v.Description,
		Content:                v.Content,
		Status:                 v.Status,
		VariantMode:            v.VariantMode,
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
		FeaturedWeight:         v.FeaturedWeight,
		DigipayBrand:           value.String(v.DigipayBrand),
		DigipayProductType:     value.Int16(v.DigipayProductType),
		SnapppayCategory:       value.String(v.SnapppayCategory),
		SnapppayCommissionType: value.Int32(v.SnapppayCommissionType),
		SeoTitle:               v.SeoTitle,
		SeoDescription:         v.SeoDescription,
	}, missing(err)
}

func (s Store) GetVariant(ctx context.Context, in catalog.GetVariantInput) (catalog.GetVariantRecord, error) {
	v, err := s.q.GetVariant(ctx, dbquery.GetVariantParams(in))
	return catalog.GetVariantRecord{
		ID:             v.ID,
		ProductID:      v.ProductID,
		Sku:            value.String(v.Sku),
		CombinationKey: v.CombinationKey,
		PriceIrr:       v.PriceIrr,
		StockAvailable: v.StockAvailable,
		Status:         v.Status,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}, missing(err)
}

func (s Store) GetVariantHeldStock(ctx context.Context, in catalog.GetVariantHeldStockInput) (string, error) {
	v, err := s.q.GetVariantHeldStock(ctx, dbquery.GetVariantHeldStockParams(in))
	return v, missing(err)
}

func (s Store) ListProductOptions(ctx context.Context, in catalog.ListProductOptionsInput) ([]catalog.ListProductOptionsRecord, error) {
	rows, err := s.q.ListProductOptions(ctx, dbquery.ListProductOptionsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ListProductOptionsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, catalog.ListProductOptionsRecord{
			OptionID:    v.OptionID,
			OptionLabel: v.OptionLabel,
			ValueID:     value.String(v.ValueID),
			ValueLabel:  value.String(v.ValueLabel),
		})
	}
	return out, nil
}

func (s Store) ListProductVariants(ctx context.Context, in catalog.ListProductVariantsInput) ([]catalog.ListProductVariantsRecord, error) {
	rows, err := s.q.ListProductVariants(ctx, dbquery.ListProductVariantsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ListProductVariantsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, catalog.ListProductVariantsRecord{
			ID:             v.ID,
			ProductID:      v.ProductID,
			Sku:            value.String(v.Sku),
			CombinationKey: v.CombinationKey,
			PriceIrr:       v.PriceIrr,
			StockAvailable: v.StockAvailable,
			Status:         v.Status,
			CreatedAt:      v.CreatedAt,
			UpdatedAt:      v.UpdatedAt,
		})
	}
	return out, nil
}

func (s Store) ListProducts(ctx context.Context, in catalog.ListProductsInput) ([]catalog.ListProductsRecord, error) {
	rows, err := s.q.ListProducts(ctx, dbquery.ListProductsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ListProductsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, catalog.ListProductsRecord{
			ID:                     v.ID,
			ShopID:                 v.ShopID,
			Title:                  v.Title,
			Description:            v.Description,
			Status:                 v.Status,
			VariantMode:            v.VariantMode,
			CreatedAt:              v.CreatedAt,
			UpdatedAt:              v.UpdatedAt,
			FeaturedWeight:         v.FeaturedWeight,
			DigipayBrand:           value.String(v.DigipayBrand),
			DigipayProductType:     value.Int16(v.DigipayProductType),
			SnapppayCategory:       value.String(v.SnapppayCategory),
			SnapppayCommissionType: value.Int32(v.SnapppayCommissionType),
			HasActive:              v.HasActive,
			DisplayPriceIrr:        v.DisplayPriceIrr,
			PriceVaries:            v.PriceVaries,
			StockAvailable:         v.StockAvailable,
			PreviewPriceIrr:        v.PreviewPriceIrr,
			PreviewPriceVaries:     v.PreviewPriceVaries,
			StockHeld:              v.StockHeld,
			CoverID:                v.CoverID,
			CoverPosition:          v.CoverPosition,
			CoverWidth:             v.CoverWidth,
			CoverHeight:            v.CoverHeight,
			CoverAlt:               v.CoverAlt,
			CoverBytes:             v.CoverBytes,
		})
	}
	return out, nil
}

func (s Store) ListPublicProducts(ctx context.Context, in catalog.ListPublicProductsInput) ([]catalog.ListPublicProductsRecord, error) {
	rows, err := s.q.ListPublicProducts(ctx, dbquery.ListPublicProductsParams{
		ShopID:      in.ShopID,
		Featured:    in.Featured,
		InStock:     in.InStock,
		MinPriceIrr: sql.NullInt64(in.MinPriceIrr),
		MaxPriceIrr: sql.NullInt64(in.MaxPriceIrr),
		SortOrder:   in.SortOrder,
		PageOffset:  in.PageOffset,
		PageLimit:   in.PageLimit,
		TitleQuery:  in.TitleQuery,
	})
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ListPublicProductsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, catalog.ListPublicProductsRecord{
			ID: v.ID, ShopID: v.ShopID, Title: v.Title, Description: producttext.Card(v.Description, v.SummarySource),
			Status: v.Status, VariantMode: v.VariantMode, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
			FeaturedWeight: v.FeaturedWeight, DisplayPriceIrr: v.DisplayPriceIrr, PriceVaries: v.PriceVaries,
			CoverID: v.CoverID, CoverPosition: v.CoverPosition, CoverWidth: v.CoverWidth, CoverHeight: v.CoverHeight, CoverAlt: v.CoverAlt, CoverBytes: v.CoverBytes,
		})
	}
	return out, nil
}

func (s Store) ListShopHeldStock(ctx context.Context, in catalog.ListShopHeldStockInput) ([]catalog.ListShopHeldStockRecord, error) {
	rows, err := s.q.ListShopHeldStock(ctx, dbquery.ListShopHeldStockParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ListShopHeldStockRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, catalog.ListShopHeldStockRecord(v))
	}
	return out, nil
}

func (s Store) ListVariantLabels(ctx context.Context, in catalog.ListVariantLabelsInput) ([]catalog.ListVariantLabelsRecord, error) {
	rows, err := s.q.ListVariantLabels(ctx, dbquery.ListVariantLabelsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ListVariantLabelsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, catalog.ListVariantLabelsRecord(v))
	}
	return out, nil
}

func (s Store) ListVariantOptionValues(ctx context.Context, in catalog.ListVariantOptionValuesInput) ([]catalog.ListVariantOptionValuesRecord, error) {
	rows, err := s.q.ListVariantOptionValues(ctx, dbquery.ListVariantOptionValuesParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]catalog.ListVariantOptionValuesRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, catalog.ListVariantOptionValuesRecord(v))
	}
	return out, nil
}

func (s Store) Values(ctx context.Context, shop, cart string) (map[string][]catalog.VariantOptionValue, error) {
	return catalog.Values(ctx, s, shop, "", cart)
}
