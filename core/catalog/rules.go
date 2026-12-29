package catalog

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"inshopa.ir/engine/core/fault"
)

const (
	DescriptionLimit = 500
	ContentLimit     = 20000
)

// Match the UTF-16 code units counted by browser maxLength.
func FitsText(text string, limit int) bool {
	for _, r := range text {
		limit -= utf16.RuneLen(r)
		if limit < 0 || r == 0 {
			return false
		}
	}
	return true
}

func validProduct(title, description, content, status string) bool {
	return len([]rune(strings.TrimSpace(title))) >= 1 && len([]rune(title)) <= 200 && FitsText(description, DescriptionLimit) && FitsText(content, ContentLimit) && (status == "draft" || status == "published" || status == "archived")
}
func validVariantMoney(price, stock int64) bool {
	return price >= 0 && price <= 1000000000000 && stock >= 0
}

func validSKU(sku *string) bool {
	return sku == nil || (len([]rune(*sku)) >= 1 && len([]rune(*sku)) <= 120 && strings.TrimSpace(*sku) == *sku)
}
func Combination(values map[string]string) string {
	if len(values) == 0 {
		return "default"
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, k+"="+values[k])
	}
	return strings.Join(pairs, ";")
}
func productOf(row LockProductRecord) Product {
	return Product{
		ID: row.ID, ShopID: row.ShopID, Title: row.Title, Description: row.Description, Content: row.Content, SEOTitle: row.SeoTitle, SEODescription: row.SeoDescription,
		Status: row.Status, VariantMode: row.VariantMode, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		SnappPayCategory: row.SnapppayCategory.String, SnappPayCommissionType: row.SnapppayCommissionType.Int32, FeaturedWeight: row.FeaturedWeight, DigipayBrand: row.DigipayBrand.String, DigipayProductType: row.DigipayProductType.Int16,
	}
}

func variantOf(row LockVariantRecord) Variant {
	out := Variant{
		ID: row.ID, ProductID: row.ProductID, CombinationKey: row.CombinationKey,
		IsDefault: row.CombinationKey == "default", OptionValues: []VariantOptionValue{},
		PriceIRR: row.PriceIrr, StockAvailable: row.StockAvailable, Status: row.Status,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.Sku.Valid {
		out.SKU = &row.Sku.String
	}
	return out
}
func variantModeError() error {
	return fault.VariantModeMismatch
}

// Available stock never includes existing holds or consumed units eligible for
// a future confirmed return. Those exact variant IDs must retain bigint room.
func safeVariantStock(ctx context.Context, store interface {
	StockWithinCapacity(context.Context, StockWithinCapacityInput) (bool, error)
}, shop, variant string, available int64) error {
	var safe bool
	catalogStockWithinCapacityRow, catalogStockWithinCapacityErr := store.StockWithinCapacity(ctx, StockWithinCapacityInput{Available: strconv.FormatInt(available, 10), Maximum: strconv.FormatInt(int64(math.MaxInt64), 10), ShopID: shop, VariantID: variant})
	if catalogStockWithinCapacityErr == nil {
		safe = catalogStockWithinCapacityRow
	}
	err := catalogStockWithinCapacityErr
	if err != nil {
		return err
	}
	if !safe {
		return fault.StockOverflow
	}
	return nil
}

func (in *Input) Normalize() error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Status == "" {
		in.Status = "draft"
	}
	in.SnappPayCategory = strings.TrimSpace(in.SnappPayCategory)
	in.DigipayBrand = strings.TrimSpace(in.DigipayBrand)
	if len([]rune(in.SnappPayCategory)) > 200 || in.SnappPayCommissionType < 0 || in.DigipayProductType < 0 || in.DigipayProductType > 4 || !validProduct(in.Title, in.Description, in.Content, in.Status) || !validVariantMoney(in.PriceIRR, in.StockAvailable) || !validSKU(in.SKU) || in.FeaturedWeight < 0 || in.FeaturedWeight > 100 {

		return fault.InvalidProduct
	}
	return nil
}
func Draft(title string, price, stock *int64) (Input, bool) {
	title = strings.TrimSpace(title)
	if !validProduct(title, "", "", "draft") || strings.ContainsRune(title, 0) || price == nil || stock == nil || !validVariantMoney(*price, *stock) {
		return Input{}, false
	}
	return Input{Title: title, Status: "draft", PriceIRR: *price, StockAvailable: *stock}, true
}
