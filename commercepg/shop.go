package commercepg

import (
	"context"
	"database/sql"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/inventory"
)

type Setup struct {
	ProductsReady, ShippingReady bool
	Province, City               string
}

func (s Store) ShopSetup(ctx context.Context, shop string) (Setup, error) {
	row, err := s.q.ShopReadSetup(ctx, dbquery.ShopReadSetupParams{ShopID: shop})
	return Setup(row), err
}

func (s Store) ProductBelongsToShop(ctx context.Context, shop, product string) (bool, error) {
	return s.q.ProductBelongsToShop(ctx, dbquery.ProductBelongsToShopParams{ShopID: shop, ProductID: product})
}

type SitemapItem struct {
	ID     string   `json:"id"`
	Images []string `json:"images"`
}

func (s Store) Sitemap(ctx context.Context, shop string) ([]SitemapItem, error) {
	rows, err := s.q.CatalogSitemap(ctx, dbquery.CatalogSitemapParams{ShopID: shop})
	if err != nil {
		return nil, err
	}
	out := make([]SitemapItem, 0)
	for _, row := range rows {
		if len(out) == 0 || out[len(out)-1].ID != row.ProductID {
			out = append(out, SitemapItem{ID: row.ProductID, Images: []string{}})
		}
		if row.ImageID != "" {
			item := &out[len(out)-1]
			item.Images = append(item.Images, row.ImageID)
		}
	}
	return out, nil
}

// LockAlertRule always requires an exact shop, including for delegated callers.
func (s Store) LockAlertRule(ctx context.Context, shop, variant string) (inventory.Rule, error) {
	return s.lockAlertRule(ctx, sql.NullString{String: shop, Valid: true}, variant)
}

// LockVariantAlert resolves the shop from the globally unique variant already
// locked by an internal inventory mutation.
func (s Store) LockVariantAlert(ctx context.Context, variant string) (inventory.Rule, error) {
	return s.lockAlertRule(ctx, sql.NullString{}, variant)
}

func (s Store) lockAlertRule(ctx context.Context, shop sql.NullString, variant string) (inventory.Rule, error) {
	row, err := s.q.StockAlertLockRule(ctx, dbquery.StockAlertLockRuleParams{ShopID: shop, VariantID: variant})
	return inventory.Rule{Shop: row.ShopID, Variant: variant, Active: row.Active, Enabled: row.Enabled, Low: row.IsLow, Available: row.StockAvailable, Threshold: row.Threshold, Episode: row.Episode}, Missing(err)
}
