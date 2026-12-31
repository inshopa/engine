-- name: ProductBelongsToShop :one
SELECT EXISTS(SELECT 1 FROM products WHERE shop_id::text=sqlc.arg(shop_id) AND id::text=sqlc.arg(product_id));

-- name: CatalogSitemap :many
SELECT p.id::text AS product_id, COALESCE(i.id::text,'')::text AS image_id
FROM products p LEFT JOIN product_images i ON i.shop_id=p.shop_id AND i.product_id=p.id
WHERE p.shop_id=sqlc.arg(shop_id) AND p.status='published'
ORDER BY p.id, i.position, i.id;

-- name: ShopReadSetup :one
SELECT EXISTS (
 SELECT 1 FROM products p JOIN product_variants v ON v.shop_id=p.shop_id AND v.product_id=p.id
 WHERE p.shop_id=sqlc.arg(shop_id) AND p.status='published' AND v.status='active'
 AND ((v.combination_key='default')=(p.variant_mode='simple'))
) AS products_ready, (s.shop_id IS NOT NULL)::boolean AS shipping_ready,
 COALESCE(s.origin_province,'')::text AS province, COALESCE(s.origin_city,'')::text AS city
FROM (SELECT 1) anchor LEFT JOIN shipping_settings s ON s.shop_id=sqlc.arg(shop_id);

-- name: StockAlertLockRule :one
SELECT ru.shop_id, v.stock_available, ru.threshold, ru.episode, ru.enabled, ru.is_low,
 (v.status='active' AND p.status<>'archived' AND ((v.combination_key='default')=(p.variant_mode='simple')))::boolean AS active
FROM stock_alert_rules ru
JOIN product_variants v ON v.shop_id=ru.shop_id AND v.id=ru.variant_id
JOIN products p ON p.shop_id=v.shop_id AND p.id=v.product_id
WHERE ru.variant_id=sqlc.arg(variant_id)
 AND ru.shop_id=COALESCE(sqlc.narg(shop_id)::uuid,(SELECT vv.shop_id FROM product_variants vv WHERE vv.id=sqlc.arg(variant_id)))
FOR UPDATE OF ru;
