package orders

import "time"

type Destination struct {
	FullName   string `json:"full_name"`
	ProvinceID string `json:"province_id"`
	CityID     string `json:"city_id"`
	Address    string `json:"address"`
	PostalCode string `json:"postal_code"`
}
type QuoteItem struct {
	ProductID string            `json:"product_id"`
	VariantID string            `json:"variant_id"`
	Title     string            `json:"title"`
	SKU       string            `json:"sku"`
	Quantity  int64             `json:"quantity"`
	UnitPrice int64             `json:"unit_price_irr"`
	Options   map[string]string `json:"options"`
}
type Quote struct {
	ID             string      `json:"id,omitempty"`
	ShopID         string      `json:"shop_id"`
	Revision       int64       `json:"cart_revision"`
	Destination    Destination `json:"destination"`
	Phone          string      `json:"phone"`
	OriginProvince string      `json:"origin_province_id"`
	OriginCity     string      `json:"origin_city_id"`
	Items          []QuoteItem `json:"items"`
	Subtotal       int64       `json:"subtotal_irr"`
	Shipping       int64       `json:"shipping_irr"`
	Total          int64       `json:"total_irr"`
	Currency       string      `json:"currency"`
	ExpiresAt      time.Time   `json:"expires_at,omitempty"`
}
