package catalog

import (
	"context"
	"time"

	"inshopa.ir/engine/core/value"
)

type CreationStore interface {
	CountProducts(ctx context.Context, in CountProductsInput) (int64, error)
	CreateProduct(ctx context.Context, in CreateProductInput) (CreateProductRecord, error)
	CreateSimpleVariant(ctx context.Context, in CreateSimpleVariantInput) (CreateSimpleVariantRecord, error)
	LockOwnedShop(ctx context.Context, in LockOwnedShopInput) (string, error)
	NewID() string
}
type EditingStore interface {
	HasActiveVariant(ctx context.Context, in HasActiveVariantInput) (bool, error)
	LockProduct(ctx context.Context, in LockProductInput) (LockProductRecord, error)
	UpdateProduct(ctx context.Context, in UpdateProductInput) (UpdateProductRecord, error)
}
type ArchivingStore interface {
	ArchiveProduct(ctx context.Context, in ArchiveProductInput) error
}
type OptionsStore interface {
	ArchiveDefaultVariant(ctx context.Context, in ArchiveDefaultVariantInput) error
	CountOptionValues(ctx context.Context, in CountOptionValuesInput) (int64, error)
	CreateOption(ctx context.Context, in CreateOptionInput) error
	CreateOptionValue(ctx context.Context, in CreateOptionValueInput) error
	DraftWithoutVariants(ctx context.Context, in DraftWithoutVariantsInput) error
	LockProductIdentity(ctx context.Context, in LockProductIdentityInput) (string, error)
	ReadOptionCounts(ctx context.Context, in ReadOptionCountsInput) (ReadOptionCountsRecord, error)
	RenameOption(ctx context.Context, in RenameOptionInput) (int64, error)
	RenameOptionValue(ctx context.Context, in RenameOptionValueInput) (int64, error)
	SetChoicesMode(ctx context.Context, in SetChoicesModeInput) error
}
type NewVariantStore interface {
	AssignVariantValue(ctx context.Context, in AssignVariantValueInput) error
	CombinationExists(ctx context.Context, in CombinationExistsInput) (bool, error)
	CreateChoiceVariant(ctx context.Context, in CreateChoiceVariantInput) (CreateChoiceVariantRecord, error)
	LockVariantMode(ctx context.Context, in LockVariantModeInput) (string, error)
	OptionValueBelongs(ctx context.Context, in OptionValueBelongsInput) (bool, error)
	ReadVariantCounts(ctx context.Context, in ReadVariantCountsInput) (ReadVariantCountsRecord, error)
	NewID() string
}
type VariantEditStore interface {
	LockVariant(ctx context.Context, in LockVariantInput) (LockVariantRecord, error)
	LockVariantMode(ctx context.Context, in LockVariantModeInput) (string, error)
	StockWithinCapacity(ctx context.Context, in StockWithinCapacityInput) (bool, error)
	UpdateVariant(ctx context.Context, in UpdateVariantInput) (UpdateVariantRecord, error)
	Audit(context.Context, string, string, any) error
	Changed(context.Context, string) error
}
type VariantArchiveStore interface {
	ArchiveVariant(ctx context.Context, in ArchiveVariantInput) (int64, error)
}
type BulkStore interface {
	BulkSetVariantStock(ctx context.Context, in BulkSetVariantStockInput) (int64, error)
	HasActiveVariant(ctx context.Context, in HasActiveVariantInput) (bool, error)
	LockProduct(ctx context.Context, in LockProductInput) (LockProductRecord, error)
	LockVariant(ctx context.Context, in LockVariantInput) (LockVariantRecord, error)
	SetProductStatus(ctx context.Context, in SetProductStatusInput) error
	StockWithinCapacity(ctx context.Context, in StockWithinCapacityInput) (bool, error)
	Audit(context.Context, string, string, any) error
	Changed(context.Context, string) error
}
type SimpleStore interface {
	ActivateDefaultVariant(ctx context.Context, in ActivateDefaultVariantInput) (ActivateDefaultVariantRecord, error)
	ArchiveChoiceVariants(ctx context.Context, in ArchiveChoiceVariantsInput) error
	CreateMissingDefault(ctx context.Context, in CreateMissingDefaultInput) (CreateMissingDefaultRecord, error)
	LockAllVariantIdentities(ctx context.Context, in LockAllVariantIdentitiesInput) ([]string, error)
	LockProduct(ctx context.Context, in LockProductInput) (LockProductRecord, error)
	ReadConvertedVariant(ctx context.Context, in ReadConvertedVariantInput) (ReadConvertedVariantRecord, error)
	ReadDefaultVariant(ctx context.Context, in ReadDefaultVariantInput) (ReadDefaultVariantRecord, error)
	ReadSimpleConversion(ctx context.Context, in ReadSimpleConversionInput) (ReadSimpleConversionRecord, error)
	RecordSimpleConversion(ctx context.Context, in RecordSimpleConversionInput) error
	SetSimpleMode(ctx context.Context, in SetSimpleModeInput) (SetSimpleModeRecord, error)
	StockWithinCapacity(ctx context.Context, in StockWithinCapacityInput) (bool, error)
	Audit(context.Context, string, string, any) error
	Changed(context.Context, string) error
}
type Visitor interface {
	ListPublicProducts(ctx context.Context, in ListPublicProductsInput) ([]ListPublicProductsRecord, error)
}
type Seller interface {
	ListProducts(ctx context.Context, in ListProductsInput) ([]ListProductsRecord, error)
}
type Reader interface {
	GetProduct(ctx context.Context, in GetProductInput) (GetProductRecord, error)
	GetVariant(ctx context.Context, in GetVariantInput) (GetVariantRecord, error)
	GetVariantHeldStock(ctx context.Context, in GetVariantHeldStockInput) (string, error)
	ListProductOptions(ctx context.Context, in ListProductOptionsInput) ([]ListProductOptionsRecord, error)
	ListProductVariants(ctx context.Context, in ListProductVariantsInput) ([]ListProductVariantsRecord, error)
	ListShopHeldStock(ctx context.Context, in ListShopHeldStockInput) ([]ListShopHeldStockRecord, error)
	ListVariantLabels(ctx context.Context, in ListVariantLabelsInput) ([]ListVariantLabelsRecord, error)
	ListVariantOptionValues(ctx context.Context, in ListVariantOptionValuesInput) ([]ListVariantOptionValuesRecord, error)
}
type ActivateDefaultVariantInput struct {
	PriceIrr       int64
	StockAvailable int64
	ShopID         string
	VariantID      string
}

type ActivateDefaultVariantRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ArchiveChoiceVariantsInput struct {
	ShopID    string
	ProductID string
}

type ArchiveDefaultVariantInput struct {
	ShopID    string
	ProductID string
}

type ArchiveProductInput struct {
	ShopID    string
	ProductID string
}

type ArchiveVariantInput struct {
	ShopID    string
	ProductID string
	VariantID string
}

type AssignVariantValueInput struct {
	ShopID    string
	ProductID string
	VariantID string
	OptionID  string
	ValueID   string
}

type BulkSetVariantStockInput struct {
	PriceIrr       int64
	StockAvailable int64
	ShopID         string
	ProductID      string
	VariantID      string
}

type CombinationExistsInput struct {
	ShopID         string
	ProductID      string
	CombinationKey string
}

type CountOptionValuesInput struct {
	ShopID    string
	ProductID string
	OptionID  string
}

type CountProductsInput struct {
	ShopID string
}

type CreateChoiceVariantInput struct {
	VariantID      string
	ShopID         string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
}

type CreateChoiceVariantRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type CreateMissingDefaultInput struct {
	VariantID string
	ShopID    string
	ProductID string
}

type CreateMissingDefaultRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type CreateOptionInput struct {
	OptionID  string
	ShopID    string
	ProductID string
	Label     string
	Position  int32
}

type CreateOptionValueInput struct {
	ValueID   string
	ShopID    string
	ProductID string
	OptionID  string
	Label     string
	Position  int32
}

type CreateProductInput struct {
	ProductID              string
	ShopID                 string
	Title                  string
	Description            string
	Content                string
	Status                 string
	FeaturedWeight         int16
	DigipayBrand           value.String
	DigipayProductType     value.Int16
	SnapppayCategory       value.String
	SnapppayCommissionType value.Int32
}

type CreateProductRecord struct {
	ID                     string
	ShopID                 string
	Title                  string
	Description            string
	Content                string
	Status                 string
	VariantMode            string
	CreatedAt              time.Time
	UpdatedAt              time.Time
	FeaturedWeight         int16
	DigipayBrand           value.String
	DigipayProductType     value.Int16
	SnapppayCategory       value.String
	SnapppayCommissionType value.Int32
	SeoTitle               string
	SeoDescription         string
}

type CreateSimpleVariantInput struct {
	VariantID      string
	ShopID         string
	ProductID      string
	Sku            value.String
	PriceIrr       int64
	StockAvailable int64
}

type CreateSimpleVariantRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type DraftWithoutVariantsInput struct {
	ShopID    string
	ProductID string
}

type HasActiveVariantInput struct {
	ShopID      string
	ProductID   string
	VariantMode string
}

type LockAllVariantIdentitiesInput struct {
	ShopID    string
	ProductID string
}

type LockOwnedShopInput struct {
	ShopID string
	UserID string
}

type LockProductInput struct {
	ShopID    string
	ProductID string
}

type LockProductRecord struct {
	ID                     string
	ShopID                 string
	Title                  string
	Description            string
	Content                string
	Status                 string
	VariantMode            string
	CreatedAt              time.Time
	UpdatedAt              time.Time
	FeaturedWeight         int16
	DigipayBrand           value.String
	DigipayProductType     value.Int16
	SnapppayCategory       value.String
	SnapppayCommissionType value.Int32
	SeoTitle               string
	SeoDescription         string
}

type LockProductIdentityInput struct {
	ShopID    string
	ProductID string
}

type LockVariantInput struct {
	ShopID    string
	ProductID string
	VariantID string
}

type LockVariantRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type LockVariantModeInput struct {
	ShopID    string
	ProductID string
}

type OptionValueBelongsInput struct {
	ShopID    string
	ProductID string
	OptionID  string
	ValueID   string
}

type ReadConvertedVariantInput struct {
	ShopID    string
	ProductID string
	VariantID string
}

type ReadConvertedVariantRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ReadDefaultVariantInput struct {
	ShopID    string
	ProductID string
}

type ReadDefaultVariantRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ReadOptionCountsInput struct {
	ShopID    string
	ProductID string
}

type ReadOptionCountsRecord struct {
	OptionCount     int64
	AssignmentCount int64
}

type ReadSimpleConversionInput struct {
	ShopID         string
	ProductID      string
	IdempotencyKey string
}

type ReadSimpleConversionRecord struct {
	RequestHash      string
	DefaultVariantID string
}

type ReadVariantCountsInput struct {
	ShopID    string
	ProductID string
}

type ReadVariantCountsRecord struct {
	VariantCount int64
	OptionCount  int64
}

type RecordSimpleConversionInput struct {
	ShopID         string
	ProductID      string
	IdempotencyKey string
	RequestHash    string
	VariantID      string
}

type RenameOptionInput struct {
	Label     string
	ShopID    string
	ProductID string
	OptionID  string
}

type RenameOptionValueInput struct {
	Label     string
	ShopID    string
	ProductID string
	OptionID  string
	ValueID   string
}

type SetChoicesModeInput struct {
	ShopID    string
	ProductID string
}

type SetProductStatusInput struct {
	Status    string
	ShopID    string
	ProductID string
}

type SetSimpleModeInput struct {
	ShopID    string
	ProductID string
}

type SetSimpleModeRecord struct {
	ID                     string
	ShopID                 string
	Title                  string
	Description            string
	Content                string
	Status                 string
	VariantMode            string
	CreatedAt              time.Time
	UpdatedAt              time.Time
	FeaturedWeight         int16
	DigipayBrand           value.String
	DigipayProductType     value.Int16
	SnapppayCategory       value.String
	SnapppayCommissionType value.Int32
	SeoTitle               string
	SeoDescription         string
}

type StockWithinCapacityInput struct {
	Available string
	Maximum   string
	ShopID    string
	VariantID string
}

type UpdateProductInput struct {
	SeoTitle               string
	SeoDescription         string
	Title                  string
	Description            string
	Content                string
	Status                 string
	DigipayBrand           value.String
	DigipayProductType     value.Int16
	SnapppayCategory       value.String
	SnapppayCommissionType value.Int32
	FeaturedWeight         int16
	ShopID                 string
	ProductID              string
}

type UpdateProductRecord struct {
	ID                     string
	ShopID                 string
	Title                  string
	Description            string
	Content                string
	Status                 string
	VariantMode            string
	CreatedAt              time.Time
	UpdatedAt              time.Time
	FeaturedWeight         int16
	DigipayBrand           value.String
	DigipayProductType     value.Int16
	SnapppayCategory       value.String
	SnapppayCommissionType value.Int32
	SeoTitle               string
	SeoDescription         string
}

type UpdateVariantInput struct {
	Sku            value.String
	PriceIrr       int64
	StockAvailable int64
	Status         string
	ShopID         string
	ProductID      string
	VariantID      string
}

type UpdateVariantRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type GetProductInput struct {
	ShopID    string
	ProductID string
	Public    bool
}

type GetProductRecord struct {
	ID                     string
	ShopID                 string
	Title                  string
	Description            string
	Content                string
	Status                 string
	VariantMode            string
	CreatedAt              time.Time
	UpdatedAt              time.Time
	FeaturedWeight         int16
	DigipayBrand           value.String
	DigipayProductType     value.Int16
	SnapppayCategory       value.String
	SnapppayCommissionType value.Int32
	SeoTitle               string
	SeoDescription         string
}

type GetVariantInput struct {
	ShopID    string
	ProductID string
	VariantID string
}

type GetVariantRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type GetVariantHeldStockInput struct {
	ShopID    string
	VariantID string
}

type ListProductOptionsInput struct {
	ShopID    string
	ProductID string
}

type ListProductOptionsRecord struct {
	OptionID    string
	OptionLabel string
	ValueID     value.String
	ValueLabel  value.String
}

type ListProductVariantsInput struct {
	ShopID    string
	ProductID string
	Public    bool
}

type ListProductVariantsRecord struct {
	ID             string
	ProductID      string
	Sku            value.String
	CombinationKey string
	PriceIrr       int64
	StockAvailable int64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ListProductsInput struct {
	Featured   bool
	ShopID     string
	Statuses   []string
	PageOffset int32
	PageLimit  int32
}

type ListProductsRecord struct {
	ID                     string
	ShopID                 string
	Title                  string
	Description            string
	Status                 string
	VariantMode            string
	CreatedAt              time.Time
	UpdatedAt              time.Time
	FeaturedWeight         int16
	DigipayBrand           value.String
	DigipayProductType     value.Int16
	SnapppayCategory       value.String
	SnapppayCommissionType value.Int32
	HasActive              bool
	DisplayPriceIrr        int64
	PriceVaries            bool
	StockAvailable         int64
	PreviewPriceIrr        int64
	PreviewPriceVaries     bool
	StockHeld              int64
	CoverID                string
	CoverPosition          int32
	CoverWidth             int32
	CoverHeight            int32
	CoverAlt               string
	CoverBytes             int64
}

type ListPublicProductsInput struct {
	ShopID      string
	Featured    bool
	InStock     bool
	MinPriceIrr value.Int64
	MaxPriceIrr value.Int64
	SortOrder   string
	PageOffset  int32
	PageLimit   int32
	TitleQuery  string
}

type ListPublicProductsRecord struct {
	ID              string
	ShopID          string
	Title           string
	Description     string
	Status          string
	VariantMode     string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	FeaturedWeight  int16
	DisplayPriceIrr int64
	PriceVaries     bool
	CoverID         string
	CoverPosition   int32
	CoverWidth      int32
	CoverHeight     int32
	CoverAlt        string
	CoverBytes      int64
}

type ListShopHeldStockInput struct {
	ShopID string
}

type ListShopHeldStockRecord struct {
	VariantID string
	Quantity  string
}

type ListVariantLabelsInput struct {
	ShopID    string
	ProductID string
	VariantID string
}

type ListVariantLabelsRecord struct {
	OptionLabel string
	ValueLabel  string
}

type ListVariantOptionValuesInput struct {
	ShopID    string
	ProductID string
	CartID    string
}

type ListVariantOptionValuesRecord struct {
	AVariantID  string
	OptionID    string
	OptionLabel string
	ValueID     string
	ValueLabel  string
}
