-- name: ListProductOptions :many
SELECT o.id::text AS option_id, o.label AS option_label, v.id AS value_id, v.label AS value_label
FROM product_options o LEFT JOIN option_values v ON v.shop_id=o.shop_id AND v.product_id=o.product_id AND v.option_id=o.id
WHERE o.shop_id=sqlc.arg(shop_id) AND o.product_id=sqlc.arg(product_id)
ORDER BY o.position,o.id,v.position,v.id;

-- name: ListProductVariants :many
SELECT v.id::text AS id,v.product_id::text AS product_id,v.sku,v.combination_key,v.price_irr,v.stock_available,v.status,v.created_at,v.updated_at
FROM product_variants v WHERE v.shop_id=sqlc.arg(shop_id) AND v.product_id=sqlc.arg(product_id)
AND (NOT sqlc.arg(public)::boolean OR (v.status='active' AND ((v.combination_key='default')=(SELECT p.variant_mode='simple' FROM products p WHERE p.shop_id=sqlc.arg(shop_id) AND p.id=sqlc.arg(product_id)))))
ORDER BY v.created_at,v.id LIMIT 1000;

-- name: ListShopHeldStock :many
SELECT variant_id::text, COALESCE(sum(quantity),0)::numeric AS quantity
FROM inventory_reservations WHERE shop_id=sqlc.arg(shop_id) AND status='held' GROUP BY variant_id;

-- name: ListVariantOptionValues :many
SELECT a.variant_id::text,o.id::text AS option_id,o.label AS option_label,v.id AS value_id,v.label AS value_label
FROM variant_option_values a
JOIN product_options o ON (o.shop_id,o.product_id,o.id)=(a.shop_id,a.product_id,a.option_id)
JOIN option_values v ON (v.shop_id,v.product_id,v.option_id,v.id)=(a.shop_id,a.product_id,a.option_id,a.value_id)
WHERE a.shop_id=sqlc.arg(shop_id) AND (sqlc.arg(product_id)::text='' OR a.product_id::text=sqlc.arg(product_id))
AND (sqlc.arg(cart_id)::text='' OR EXISTS(SELECT 1 FROM cart_items i WHERE i.cart_id::text=sqlc.arg(cart_id) AND i.variant_id=a.variant_id))
ORDER BY o.position,o.id,v.position,v.id;

-- name: GetVariant :one
SELECT id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at
FROM product_variants WHERE shop_id::text=sqlc.arg(shop_id) AND product_id::text=sqlc.arg(product_id) AND id::text=sqlc.arg(variant_id);

-- name: GetVariantHeldStock :one
SELECT COALESCE(sum(quantity),0)::numeric AS quantity FROM inventory_reservations
WHERE shop_id::text=sqlc.arg(shop_id) AND variant_id=sqlc.arg(variant_id) AND status='held';

-- name: ListVariantLabels :many
SELECT o.label AS option_label,v.label AS value_label
FROM variant_option_values a
JOIN product_options o ON o.shop_id=a.shop_id AND o.product_id=a.product_id AND o.id=a.option_id
JOIN option_values v ON v.shop_id=a.shop_id AND v.product_id=a.product_id AND v.option_id=a.option_id AND v.id=a.value_id
WHERE a.shop_id=sqlc.arg(shop_id) AND a.product_id=sqlc.arg(product_id) AND a.variant_id=sqlc.arg(variant_id)
ORDER BY o.position,o.id;
-- name: ListProductImages :many
SELECT p.id::text AS id,p.position,p.alt_text,m.width,m.height,m.size_bytes
FROM product_images p JOIN media_objects m ON m.shop_id=p.shop_id AND m.id=p.media_object_id
WHERE p.shop_id=sqlc.arg(shop_id) AND p.product_id=sqlc.arg(product_id) ORDER BY p.position,p.id;
