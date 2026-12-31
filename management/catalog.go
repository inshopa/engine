// Package management provides the seller HTTP contract for both Go hosts.
package management

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/inventory"
	"net/http"
	"strconv"
	"strings"
)

type CatalogWriter interface {
	SetAlert(context.Context, string, string, string, int64, bool) error
	catalog.CreationStore
	catalog.EditingStore
	catalog.ArchivingStore
	catalog.OptionsStore
	catalog.NewVariantStore
	catalog.VariantEditStore
	catalog.VariantArchiveStore
	catalog.BulkStore
	catalog.SimpleStore
}
type CatalogReader interface {
	AlertRules(context.Context, string, string) ([]inventory.AlertRule, error)
	catalog.Reader
	catalog.Seller
}
type HTTP struct {
	Decode func(http.ResponseWriter, *http.Request, any) bool
	Fail   func(http.ResponseWriter, *http.Request, error)
	JSON   func(http.ResponseWriter, int, any)
	Error  func(int, string, string) error
}
type Catalog[P any, T CatalogWriter] struct {
	HTTP
	Read         CatalogReader
	ShopActor    func(*http.Request, ...string) (P, error)
	ProductOwner func(*http.Request) (P, error)
	Owner        func(P) string
	Authorized   func(P) core.Within[T]
	Limit        func(P) int
	Images       func(context.Context, string, string) ([]ProductImage, error)
	NewID        func() string
}
type Operations struct {
	PatchImage          http.HandlerFunc
	PrepareImageUpload  http.HandlerFunc
	AttachImage         http.HandlerFunc
	DeleteImage         http.HandlerFunc
	SellerOrders        http.HandlerFunc
	SellerOrder         http.HandlerFunc
	Fulfillment         http.HandlerFunc
	OpsSellerRefunds    http.HandlerFunc
	OpsUpdateRefund     http.HandlerFunc
	GetShipping         http.HandlerFunc
	UpdateShipping      http.HandlerFunc
	ListGateways        http.HandlerFunc
	CreateGateway       http.HandlerFunc
	TogglePaymentMethod http.HandlerFunc
}

func (s Catalog[P, T]) Register(mux *http.ServeMux, ops Operations) {
	mux.HandleFunc("GET /v1/shops/{shopId}/products", s.listProducts)
	mux.HandleFunc("POST /v1/shops/{shopId}/products/bulk-create", s.bulkCreateProducts)
	mux.HandleFunc("POST /v1/shops/{shopId}/products/bulk-edit", s.bulkEditCatalog)
	mux.HandleFunc("POST /v1/shops/{shopId}/products", s.createProduct)
	mux.HandleFunc("GET /v1/shops/{shopId}/products/{productId}", s.getProduct)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/products/{productId}", s.updateProduct)
	mux.HandleFunc("DELETE /v1/shops/{shopId}/products/{productId}", s.archiveProduct)
	mux.HandleFunc("GET /v1/shops/{shopId}/products/{productId}/options", s.getOptions)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/products/{productId}/options", s.updateOptions)
	mux.HandleFunc("GET /v1/shops/{shopId}/products/{productId}/variants", s.listVariants)
	mux.HandleFunc("POST /v1/shops/{shopId}/products/{productId}/variants", s.createVariant)
	mux.HandleFunc("GET /v1/shops/{shopId}/products/{productId}/variants/{variantId}", s.getVariant)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/products/{productId}/variants/{variantId}", s.updateVariant)
	mux.HandleFunc("DELETE /v1/shops/{shopId}/products/{productId}/variants/{variantId}", s.archiveVariant)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/products/{productId}/images/{imageId}", ops.PatchImage)
	mux.HandleFunc("POST /v1/shops/{shopId}/products/{productId}/convert-to-simple", s.convertToSimple)
	mux.HandleFunc("POST /v1/shops/{shopId}/products/{productId}/image-uploads", ops.PrepareImageUpload)
	mux.HandleFunc("POST /v1/shops/{shopId}/products/{productId}/images", ops.AttachImage)
	mux.HandleFunc("DELETE /v1/shops/{shopId}/products/{productId}/images/{imageId}", ops.DeleteImage)
	mux.HandleFunc("GET /v1/shops/{shopId}/products/{productId}/stock-alerts", s.alerts)
	mux.HandleFunc("PUT /v1/shops/{shopId}/products/{productId}/variants/{variantId}/stock-alert", s.alerts)
	mux.HandleFunc("GET /v1/shops/{shopId}/orders", ops.SellerOrders)
	mux.HandleFunc("GET /v1/shops/{shopId}/orders/{orderId}", ops.SellerOrder)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/orders/{orderId}/fulfillment", ops.Fulfillment)
	mux.HandleFunc("GET /v1/shops/{shopId}/refund-requests", ops.OpsSellerRefunds)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/refund-requests/{refundId}", ops.OpsUpdateRefund)
	mux.HandleFunc("GET /v1/shops/{shopId}/shipping", ops.GetShipping)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/shipping", ops.UpdateShipping)
	mux.HandleFunc("GET /v1/shops/{shopId}/gateway-versions", ops.ListGateways)
	mux.HandleFunc("POST /v1/shops/{shopId}/gateway-versions", ops.CreateGateway)
	mux.HandleFunc("PATCH /v1/shops/{shopId}/payment-methods/{provider}", ops.TogglePaymentMethod)
}

type Product = catalog.Product
type Variant = catalog.Variant
type newProductInput = catalog.Input
type ProductImage struct {
	AltText   string `json:"alt_text,omitempty"`
	ID        string `json:"id"`
	URL       string `json:"url"`
	Position  int    `json:"position"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	SizeBytes int64  `json:"size_bytes"`
}

func CoverImage(v catalog.Cover) *ProductImage {
	if v.ID == "" {
		return nil
	}
	return &ProductImage{ID: v.ID, AltText: v.Alt, URL: "/v1/media/" + v.ID, Position: int(v.Position), Width: int(v.Width), Height: int(v.Height), SizeBytes: v.Bytes}
}
func CatalogPage(r *http.Request) (int, int) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit < 1 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	if offset > 1000000 {
		offset = 1000000
	}
	return limit, offset
}

type sellerListProduct struct {
	Product
	PreviewPriceIRR    *int64        `json:"preview_price_irr,omitempty"`
	PreviewPriceVaries bool          `json:"preview_price_varies"`
	DisplayPriceIRR    *int64        `json:"display_price_irr"`
	PriceVaries        bool          `json:"price_varies"`
	StockAvailable     int64         `json:"stock_available"`
	StockHeld          int64         `json:"stock_held"`
	Cover              *ProductImage `json:"cover,omitempty"`
}
type draftRow struct {
	Title string `json:"title"`
	Price *int64 `json:"price_irr"`
	Stock *int64 `json:"stock_available"`
}

func (row draftRow) product() (newProductInput, bool) {

	return catalog.Draft(row.Title, row.Price, row.Stock)
}
func (s Catalog[P, T]) listProducts(w http.ResponseWriter, r *http.Request) {
	if _, err := s.ShopActor(r, "products"); err != nil {
		s.Fail(w, r, err)
		return
	}
	statuses := r.URL.Query()["status"]
	for _, status := range statuses {
		switch status {
		case "draft", "published", "archived":
		default:
			s.Fail(w, r, s.Error(422, "INVALID_STATUS", "errors.invalid_status"))
			return
		}
	}
	s.writeOwnerProducts(w, r, r.PathValue("shopId"), statuses)
}
func (s Catalog[P, T]) bulkCreateProducts(w http.ResponseWriter, r *http.Request) {
	p, err := s.ShopActor(r, "products")
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var in struct {
		Products []draftRow `json:"products"`
	}
	if !s.Decode(w, r, &in) {
		return
	}
	if len(in.Products) == 0 || len(in.Products) > 500 || s.Limit(p) > 0 && len(in.Products) > s.Limit(p) {
		s.Fail(w, r, s.Error(422, "INVALID_PRODUCT", "errors.invalid_product"))
		return
	}
	items := make([]newProductInput, len(in.Products))
	for i, row := range in.Products {
		item, ok := row.product()
		if !ok {
			s.Fail(w, r, s.Error(422, "INVALID_PRODUCT", "errors.invalid_product"))
			return
		}
		items[i] = item
	}
	if _, _, err = s.createCatalogProducts(r, p, items); err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 201, map[string]int{"created_products": len(items)})
}
func (s Catalog[P, T]) bulkEditCatalog(w http.ResponseWriter, r *http.Request) {
	p, err := s.ShopActor(r, "products")
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var in catalog.BulkEdit
	if !s.Decode(w, r, &in) {
		return
	}
	if err = in.Validate(); err != nil {
		s.Fail(w, r, err)
		return
	}
	err = s.Authorized(p)(r.Context(), func(x T) error {
		return catalog.ApplyBulk(r.Context(), x, r.PathValue("shopId"), catalog.BulkEdit(in))
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]any{"updated_products": len(in.Products), "updated_variants": len(in.Variants)})
}
func (s Catalog[P, T]) createProduct(w http.ResponseWriter, r *http.Request) {
	p, err := s.ShopActor(r, "products")
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var in newProductInput
	if !s.Decode(w, r, &in) {
		return
	}

	if err := in.Normalize(); err != nil {
		s.Fail(w, r, err)
		return
	}
	out, variant, err := s.createCatalogProducts(r, p, []newProductInput{in})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 201, map[string]any{"product": out, "default_variant": variant})
}
func (s Catalog[P, T]) getProduct(w http.ResponseWriter, r *http.Request) {
	if _, err := s.ProductOwner(r); err != nil {
		s.Fail(w, r, err)
		return
	}
	s.writeProduct(w, r, r.PathValue("shopId"), false)
}
func (s Catalog[P, T]) updateProduct(w http.ResponseWriter, r *http.Request) {
	p, ownerErr := s.ProductOwner(r)
	if ownerErr != nil {
		s.Fail(w, r, ownerErr)
		return
	}
	var in catalog.Patch
	if !s.Decode(w, r, &in) {
		return
	}
	out, err := core.Run(r.Context(), s.Authorized(p), func(ctx context.Context, x T) (Product, error) {
		return catalog.Edit(ctx, x, r.PathValue("shopId"), r.PathValue("productId"), catalog.Patch(in))
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, out)
}
func (s Catalog[P, T]) archiveProduct(w http.ResponseWriter, r *http.Request) {
	p, err := s.ProductOwner(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	err = s.Authorized(p)(r.Context(), func(x T) error {
		return catalog.Archive(r.Context(), x, r.PathValue("shopId"), r.PathValue("productId"))
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]any{"archived": true})
}
func (s Catalog[P, T]) getOptions(w http.ResponseWriter, r *http.Request) {
	if _, err := s.ProductOwner(r); err != nil {
		s.Fail(w, r, err)
		return
	}
	out, err := catalog.Options(r.Context(), s.Read, r.PathValue("shopId"), r.PathValue("productId"))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]any{"options": out})
}
func (s Catalog[P, T]) updateOptions(w http.ResponseWriter, r *http.Request) {
	p, ownerErr := s.ProductOwner(r)
	if ownerErr != nil {
		s.Fail(w, r, ownerErr)
		return
	}
	var in catalog.Definition
	if !s.Decode(w, r, &in) {
		return
	}

	if err := in.Prepare(s.NewID); err != nil {
		s.Fail(w, r, err)
		return
	}
	err := s.Authorized(p)(r.Context(), func(x T) error {
		return catalog.SetOptions(r.Context(), x, r.PathValue("shopId"), r.PathValue("productId"), in)
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.getOptions(w, r)
}
func (s Catalog[P, T]) listVariants(w http.ResponseWriter, r *http.Request) {
	if _, err := s.ProductOwner(r); err != nil {
		s.Fail(w, r, err)
		return
	}
	out, err := catalog.Variants(r.Context(), s.Read, r.PathValue("shopId"), r.PathValue("productId"), false)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]any{"variants": out})
}
func (s Catalog[P, T]) createVariant(w http.ResponseWriter, r *http.Request) {
	p, ownerErr := s.ProductOwner(r)
	if ownerErr != nil {
		s.Fail(w, r, ownerErr)
		return
	}
	var in catalog.VariantInput
	if !s.Decode(w, r, &in) {
		return
	}
	shopID, productID := r.PathValue("shopId"), r.PathValue("productId")
	out, err := core.Run(r.Context(), s.Authorized(p), func(ctx context.Context, x T) (Variant, error) {
		return catalog.CreateVariant(ctx, x, shopID, productID, in)
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	variants := []Variant{out}
	if err = catalog.Attach(r.Context(), s.Read, shopID, productID, variants); err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 201, variants[0])
}
func (s Catalog[P, T]) getVariant(w http.ResponseWriter, r *http.Request) {
	if _, err := s.ProductOwner(r); err != nil {
		s.Fail(w, r, err)
		return
	}
	v, labels, err := catalog.VariantByID(r.Context(), s.Read, r.PathValue("shopId"), r.PathValue("productId"), r.PathValue("variantId"))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]any{"variant": v, "option_labels": labels})
}
func (s Catalog[P, T]) updateVariant(w http.ResponseWriter, r *http.Request) {
	p, err := s.ProductOwner(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var in catalog.Change
	if !s.Decode(w, r, &in) {
		return
	}
	out, err := core.Run(r.Context(), s.Authorized(p), func(ctx context.Context, x T) (Variant, error) {
		return catalog.EditVariant(ctx, x, r.PathValue("shopId"), r.PathValue("productId"), r.PathValue("variantId"), in)
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	variants := []Variant{out}
	if err = catalog.Attach(r.Context(), s.Read, r.PathValue("shopId"), out.ProductID, variants); err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, variants[0])
}
func (s Catalog[P, T]) archiveVariant(w http.ResponseWriter, r *http.Request) {
	p, err := s.ProductOwner(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	err = s.Authorized(p)(r.Context(), func(x T) error {
		return catalog.ArchiveVariant(r.Context(), x, r.PathValue("shopId"), r.PathValue("productId"), r.PathValue("variantId"))
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]any{"archived": true})
}
func (s Catalog[P, T]) convertToSimple(w http.ResponseWriter, r *http.Request) {
	p, err := s.ProductOwner(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 128 {
		s.Fail(w, r, s.Error(400, "IDEMPOTENCY_KEY_REQUIRED", "errors.idempotency_key_required"))
		return
	}
	var in catalog.Simple
	if !s.Decode(w, r, &in) {
		return
	}
	if !in.Valid() {
		s.Fail(w, r, s.Error(422, "INVALID_VARIANT", "errors.simple_conversion_values_required"))
		return
	}
	raw, _ := json.Marshal(in)
	requestHash := fmt.Sprintf("%x", sha256.Sum256(raw))
	shop, product := r.PathValue("shopId"), r.PathValue("productId")
	v, err := core.Run(r.Context(), s.Authorized(p), func(ctx context.Context, x T) (catalog.Created, error) {
		return catalog.Convert(ctx, x, shop, product, key, requestHash, s.NewID(), in)
	})

	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]any{"product": v.Product, "default_variant": v.Variant})
}
func (s Catalog[P, T]) writeOwnerProducts(w http.ResponseWriter, r *http.Request, shopID string, statuses []string) {
	limit, offset := CatalogPage(r)
	featured := false
	if raw := r.URL.Query().Get("featured"); raw != "" {
		var err error
		featured, err = strconv.ParseBool(raw)
		if err != nil {
			s.Fail(w, r, s.Error(422, "INVALID_PRODUCT", "errors.invalid_product"))
			return
		}
	}

	rows, err := catalog.Owned(r.Context(), s.Read, catalog.ListProductsInput{ShopID: shopID, Statuses: statuses, Featured: featured, PageLimit: int32(limit), PageOffset: int32(offset)})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	out := make([]sellerListProduct, 0, len(rows))
	for _, v := range rows {
		out = append(out, sellerListProduct{Product: v.Product, PreviewPriceIRR: v.PreviewPriceIRR, PreviewPriceVaries: v.PreviewPriceVaries, DisplayPriceIRR: v.DisplayPriceIRR, PriceVaries: v.PriceVaries, StockAvailable: v.StockAvailable, StockHeld: v.StockHeld, Cover: CoverImage(v.Cover)})
	}
	s.JSON(w, 200, map[string]any{"products": out, "limit": limit, "offset": offset})
}
func (s Catalog[P, T]) createCatalogProducts(r *http.Request, p P, items []newProductInput) (Product, Variant, error) {
	v, err := core.Run(r.Context(), s.Authorized(p), func(ctx context.Context, x T) (catalog.Created, error) {
		return catalog.Create(ctx, x, r.PathValue("shopId"), s.Owner(p), s.Limit(p), items)
	})
	return v.Product, v.Variant, err
}
func (s Catalog[P, T]) writeProduct(w http.ResponseWriter, r *http.Request, shopID string, public bool) {
	store := s.Read
	p, err := catalog.ProductByID(r.Context(), store, shopID, r.PathValue("productId"), public)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	variants, options, err := catalog.Details(r.Context(), store, p, public)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	images, err := s.Images(r.Context(), shopID, p.ID)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.JSON(w, 200, map[string]any{"product": p, "variants": variants, "options": options, "images": images})
}
