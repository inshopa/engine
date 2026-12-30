package storefront

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/value"
	"inshopa.ir/engine/management"
)

type storefrontProduct struct {
	Cover *management.ProductImage `json:"cover,omitempty"`
	catalog.Product
	DisplayPriceIRR *int64 `json:"display_price_irr"`
	PriceVaries     bool   `json:"price_varies"`
}

func (s API[T, R]) publicProductListParams(query url.Values) (catalog.ListPublicProductsInput, error) {
	params := catalog.ListPublicProductsInput{TitleQuery: query.Get("q"), SortOrder: query.Get("sort")}
	invalid := s.Error(422, "INVALID_PRODUCT_DISCOVERY", "errors.invalid_product_discovery")
	for _, key := range []string{"q", "featured", "in_stock", "min_price_irr", "max_price_irr", "sort"} {
		if len(query[key]) > 1 {
			return params, invalid
		}
	}
	if !utf8.ValidString(params.TitleQuery) || strings.ContainsRune(params.TitleQuery, 0) || utf8.RuneCountInString(params.TitleQuery) > 200 {
		return params, invalid
	}
	switch params.SortOrder {
	case "", "newest", "price_asc", "price_desc":
	default:
		return params, invalid
	}
	for key, dst := range map[string]*bool{"featured": &params.Featured, "in_stock": &params.InStock} {
		if raw := query.Get(key); raw != "" {
			value, err := strconv.ParseBool(raw)
			if err != nil {
				return params, invalid
			}
			*dst = value
		}
	}
	for key, dst := range map[string]*value.Int64{"min_price_irr": &params.MinPriceIrr, "max_price_irr": &params.MaxPriceIrr} {
		if raw := query.Get(key); raw != "" {
			amount, err := strconv.ParseUint(raw, 10, 53)
			if err != nil {
				return params, invalid
			}
			*dst = value.Int64{Int64: int64(amount), Valid: true}
		}
	}
	if params.MinPriceIrr.Valid && params.MaxPriceIrr.Valid && params.MinPriceIrr.Int64 > params.MaxPriceIrr.Int64 {
		return params, invalid
	}
	return params, nil
}

func (s API[T, R]) publicProducts(w http.ResponseWriter, r *http.Request) {
	shopID, err := s.Resolve(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		s.Fail(w, r, s.Error(422, "INVALID_PRODUCT_DISCOVERY", "errors.invalid_product_discovery"))
		return
	}
	params, err := s.publicProductListParams(query)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	limit, offset := management.CatalogPage(r)
	params.ShopID, params.PageLimit, params.PageOffset = shopID, int32(limit+1), int32(offset)

	rows, hasMore, err := catalog.Public(r.Context(), s.Read, params)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	out := make([]storefrontProduct, 0, len(rows))
	for _, v := range rows {
		out = append(out, storefrontProduct{Product: v.Product, PriceVaries: v.PriceVaries, DisplayPriceIRR: v.DisplayPriceIRR, Cover: management.CoverImage(v.Cover)})
	}
	s.JSON(w, 200, map[string]any{"products": out, "limit": limit, "offset": offset, "has_more": hasMore})
}

func (s API[T, R]) publicProduct(w http.ResponseWriter, r *http.Request) {
	shopID, err := s.Resolve(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	store := s.Read
	p, err := catalog.ProductByID(r.Context(), store, shopID, r.PathValue("productId"), true)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	variants, options, err := catalog.Details(r.Context(), store, p, true)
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
