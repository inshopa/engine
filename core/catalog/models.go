package catalog

import "time"

type Product struct {
	SEOTitle               string    `json:"seo_title,omitempty"`
	SEODescription         string    `json:"seo_description,omitempty"`
	SnappPayCategory       string    `json:"snapppay_category,omitempty"`
	SnappPayCommissionType int32     `json:"snapppay_commission_type,omitempty"`
	DigipayBrand           string    `json:"digipay_brand,omitempty"`
	DigipayProductType     int16     `json:"digipay_product_type,omitempty"`
	ID                     string    `json:"id"`
	ShopID                 string    `json:"shop_id"`
	Title                  string    `json:"title"`
	Description            string    `json:"description"`
	Content                string    `json:"content,omitempty"`
	Status                 string    `json:"status"`
	VariantMode            string    `json:"variant_mode"`
	FeaturedWeight         int16     `json:"featured_weight"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

type Variant struct {
	ID             string               `json:"id"`
	ProductID      string               `json:"product_id"`
	SKU            *string              `json:"sku"`
	CombinationKey string               `json:"combination_key"`
	IsDefault      bool                 `json:"is_default"`
	OptionValues   []VariantOptionValue `json:"option_values"`
	PriceIRR       int64                `json:"price_irr"`
	StockAvailable int64                `json:"stock_available"`
	StockHeld      *int64               `json:"stock_held,omitempty"`
	Status         string               `json:"status"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
}

type VariantOptionValue struct {
	OptionID    string `json:"option_id"`
	OptionLabel string `json:"option_label"`
	ValueID     string `json:"value_id"`
	ValueLabel  string `json:"value_label"`
}

type Input struct {
	Title                  string  `json:"title"`
	Description            string  `json:"description"`
	Content                string  `json:"content"`
	Status                 string  `json:"status"`
	PriceIRR               int64   `json:"price_irr"`
	StockAvailable         int64   `json:"stock_available"`
	SKU                    *string `json:"sku"`
	DigipayBrand           string  `json:"digipay_brand"`
	SnappPayCategory       string  `json:"snapppay_category"`
	SnappPayCommissionType int32   `json:"snapppay_commission_type"`
	DigipayProductType     int16   `json:"digipay_product_type"`
	FeaturedWeight         int16   `json:"featured_weight"`
}

type ProductEdit struct {
	ID        string    `json:"id"`
	UpdatedAt time.Time `json:"expected_updated_at"`
	Status    *string   `json:"status"`
}
type VariantEdit struct {
	ID            string    `json:"id"`
	ProductID     string    `json:"product_id"`
	UpdatedAt     time.Time `json:"expected_updated_at"`
	ExpectedStock *int64    `json:"expected_stock_available"`
	Price         *int64    `json:"price_irr"`
	Stock         *int64    `json:"stock_available"`
}
type BulkEdit struct {
	Products []ProductEdit `json:"products"`
	Variants []VariantEdit `json:"variants"`
}
