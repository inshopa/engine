package catalog

import (
	"strings"

	"inshopa.ir/engine/core/fault"
)

type Fields struct {
	SEOTitle               *string `json:"seo_title"`
	SEODescription         *string `json:"seo_description"`
	Title                  *string `json:"title"`
	Description            *string `json:"description"`
	Content                *string `json:"content"`
	Status                 *string `json:"status"`
	DigipayBrand           *string `json:"digipay_brand"`
	SnappPayCategory       *string `json:"snapppay_category"`
	SnappPayCommissionType *int32  `json:"snapppay_commission_type"`
	DigipayProductType     *int16  `json:"digipay_product_type"`
	FeaturedWeight         *int16  `json:"featured_weight"`
}

type Patch struct {
	Fields
	Expected Fields `json:"expected"`
}

// Compare only edited fields against the row locked by CatalogLockProduct.
// Apply the whole patch or none of it, including explicit clears and zeroes.
func (patch Patch) Apply(current *Product) error {
	next := *current
	if patch.Fields == (Fields{}) {
		return fault.ProductSnapshotRequired
	}
	expected := patch.Expected
	for _, err := range []error{
		patchProductField(&next.SEOTitle, patch.SEOTitle, expected.SEOTitle),
		patchProductField(&next.SEODescription, patch.SEODescription, expected.SEODescription),
		patchProductField(&next.Title, patch.Title, expected.Title),
		patchProductField(&next.Description, patch.Description, expected.Description),
		patchProductField(&next.Content, patch.Content, expected.Content),
		patchProductField(&next.Status, patch.Status, expected.Status),
		patchProductField(&next.DigipayBrand, patch.DigipayBrand, expected.DigipayBrand),
		patchProductField(&next.DigipayProductType, patch.DigipayProductType, expected.DigipayProductType),
		patchProductField(&next.SnappPayCategory, patch.SnappPayCategory, expected.SnappPayCategory),
		patchProductField(&next.SnappPayCommissionType, patch.SnappPayCommissionType, expected.SnappPayCommissionType),
		patchProductField(&next.FeaturedWeight, patch.FeaturedWeight, expected.FeaturedWeight),
	} {
		if err != nil {
			return err
		}
	}
	next.SEOTitle = strings.TrimSpace(next.SEOTitle)
	next.SEODescription = strings.TrimSpace(next.SEODescription)
	if len([]rune(next.SEOTitle)) > 200 || len([]rune(next.SEODescription)) > 320 {
		return fault.InvalidProduct
	}
	if patch.Title != nil {
		next.Title = strings.TrimSpace(next.Title)
	}
	if patch.DigipayBrand != nil {
		next.DigipayBrand = strings.TrimSpace(next.DigipayBrand)
	}
	if patch.SnappPayCategory != nil {
		next.SnappPayCategory = strings.TrimSpace(next.SnappPayCategory)
	}
	*current = next
	return nil
}

func patchProductField[T comparable](field *T, value, expected *T) error {
	if (value == nil) != (expected == nil) {
		return fault.ProductSnapshotRequired
	}
	if value != nil {
		if *field != *expected {
			return fault.ProductChanged
		}
		*field = *value
	}
	return nil
}
