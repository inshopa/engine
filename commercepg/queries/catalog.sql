-- name: ListProducts :many
WITH page AS (
  SELECT p.* FROM products p
  WHERE p.shop_id = sqlc.arg(shop_id)
    AND (sqlc.arg(statuses)::text[] IS NULL OR p.status = ANY(sqlc.arg(statuses)::text[]))
    AND (NOT sqlc.arg(featured)::boolean OR p.featured_weight>0)
  ORDER BY CASE WHEN sqlc.arg(featured)::boolean THEN p.featured_weight ELSE 0 END DESC, p.created_at DESC, p.id DESC
  LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset)
), variants AS (
  -- Match the editor's ListProductVariants window, including archived reservations.
  SELECT p.id AS product_id, v.id, v.price_irr, v.stock_available, v.status
  FROM page p CROSS JOIN LATERAL (
    SELECT v.id, v.price_irr, v.stock_available, v.status FROM product_variants v
    WHERE v.shop_id=p.shop_id AND v.product_id=p.id
    ORDER BY v.created_at, v.id LIMIT 1000
  ) v
), inventory AS (
  SELECT v.product_id,
         min(v.price_irr) FILTER (WHERE v.status='active') AS minimum,
         max(v.price_irr) FILTER (WHERE v.status='active') AS maximum,
         sum(v.stock_available) FILTER (WHERE v.status='active') AS available,
         min(v.price_irr) FILTER (WHERE v.status='active' AND v.stock_available>0 AND v.price_irr>0) AS preview_min,
         max(v.price_irr) FILTER (WHERE v.status='active' AND v.stock_available>0 AND v.price_irr>0) AS preview_max
  FROM variants v GROUP BY v.product_id
), held AS (
  SELECT v.product_id, sum(r.quantity) AS quantity
  FROM variants v JOIN inventory_reservations r ON r.variant_id=v.id AND r.shop_id=sqlc.arg(shop_id)
  WHERE r.status='held' GROUP BY v.product_id
)
SELECT p.id::text AS id, p.shop_id::text AS shop_id, p.title, p.description, p.status, p.variant_mode,
       p.created_at, p.updated_at, p.featured_weight, p.digipay_brand, p.digipay_product_type, p.snapppay_category, p.snapppay_commission_type,
       (inventory.minimum IS NOT NULL)::boolean AS has_active,
       coalesce(inventory.minimum, 0)::bigint AS display_price_irr,
       coalesce(inventory.minimum <> inventory.maximum, false)::boolean AS price_varies,
       coalesce(inventory.available, 0)::bigint AS stock_available,
       coalesce(inventory.preview_min, 0)::bigint AS preview_price_irr,
       coalesce(inventory.preview_min <> inventory.preview_max, false)::boolean AS preview_price_varies,
       coalesce(held.quantity, 0)::bigint AS stock_held,
       coalesce(cover.id::text, '')::text AS cover_id, coalesce(cover.position, 0)::int AS cover_position,
       coalesce(cover.width, 0)::int AS cover_width, coalesce(cover.height, 0)::int AS cover_height,
       coalesce(cover.alt_text, '')::text AS cover_alt, coalesce(cover.size_bytes, 0)::bigint AS cover_bytes
FROM page p
LEFT JOIN inventory ON inventory.product_id=p.id
LEFT JOIN held ON held.product_id=p.id
LEFT JOIN LATERAL (
  SELECT i.id, i.position, i.alt_text, m.width, m.height, m.size_bytes
  FROM product_images i JOIN media_objects m ON m.shop_id=i.shop_id AND m.id=i.media_object_id
  WHERE i.shop_id=p.shop_id AND i.product_id=p.id
  ORDER BY i.position, i.id LIMIT 1
) cover ON true
ORDER BY CASE WHEN sqlc.arg(featured)::boolean THEN p.featured_weight ELSE 0 END DESC, p.created_at DESC, p.id DESC;

-- name: GetProduct :one
SELECT id::text, shop_id::text, title, description, content, status, variant_mode, created_at, updated_at, featured_weight, digipay_brand, digipay_product_type, snapppay_category, snapppay_commission_type, seo_title, seo_description
FROM products
WHERE shop_id = sqlc.arg(shop_id) AND id::text = sqlc.arg(product_id)
  AND (NOT sqlc.arg(public)::boolean OR status = 'published');

-- name: ListPublicProducts :many
WITH normalization AS (
  -- Arabic yeh and kaf, both Arabic-script digit sets, half-space and nonbreaking spaces.
  SELECT U&'\064A\0643\06F0\06F1\06F2\06F3\06F4\06F5\06F6\06F7\06F8\06F9\0660\0661\0662\0663\0664\0665\0666\0667\0668\0669\200C\00A0\202F' AS source_chars,
         U&'\06CC\06A901234567890123456789   ' AS target_chars
), search AS (
  SELECT trim(regexp_replace(
    translate(lower(sqlc.arg(title_query)::text), source_chars, target_chars),
    '[[:space:]]+', ' ', 'g'
  )) AS title, source_chars, target_chars
  FROM normalization
)
SELECT p.id::text AS id, p.shop_id::text AS shop_id, p.title, p.description, CASE WHEN btrim(p.description) = '' THEN p.content ELSE '' END::text AS summary_source, p.status, p.variant_mode,
       p.created_at, p.updated_at, p.featured_weight,
       coalesce(price.minimum, 0)::bigint AS display_price_irr,
       coalesce(price.minimum <> price.maximum, false)::boolean AS price_varies,
       coalesce(cover.id::text, '')::text AS cover_id, coalesce(cover.position, 0)::int AS cover_position,
       coalesce(cover.width, 0)::int AS cover_width, coalesce(cover.height, 0)::int AS cover_height,
       coalesce(cover.alt_text, '')::text AS cover_alt, coalesce(cover.size_bytes, 0)::bigint AS cover_bytes
FROM products p
CROSS JOIN search
LEFT JOIN LATERAL (
  SELECT min(v.price_irr) AS minimum, max(v.price_irr) AS maximum
  FROM product_variants v
  WHERE v.shop_id = p.shop_id AND v.product_id = p.id AND v.status = 'active'
    AND ((v.combination_key = 'default') = (p.variant_mode = 'simple'))
    AND v.stock_available > 0 AND v.price_irr > 0
) price ON true
LEFT JOIN LATERAL (
  SELECT i.id, i.position, i.alt_text, m.width, m.height, m.size_bytes
  FROM product_images i JOIN media_objects m ON m.shop_id=i.shop_id AND m.id=i.media_object_id
  WHERE i.shop_id=p.shop_id AND i.product_id=p.id
  ORDER BY i.position, i.id LIMIT 1
) cover ON true
WHERE p.shop_id = sqlc.arg(shop_id)
  AND p.status = 'published'
  AND (NOT sqlc.arg(featured)::boolean OR p.featured_weight > 0)
  AND (search.title = '' OR strpos(trim(regexp_replace(
    translate(lower(p.title), search.source_chars, search.target_chars),
    '[[:space:]]+', ' ', 'g'
  )), search.title) > 0)
  AND (NOT sqlc.arg(in_stock)::boolean OR price.minimum IS NOT NULL)
  AND (sqlc.narg(min_price_irr)::bigint IS NULL OR price.minimum >= sqlc.narg(min_price_irr)::bigint)
  AND (sqlc.narg(max_price_irr)::bigint IS NULL OR price.minimum <= sqlc.narg(max_price_irr)::bigint)
ORDER BY CASE WHEN sqlc.arg(sort_order)::text = '' AND sqlc.arg(featured)::boolean THEN p.featured_weight END DESC NULLS LAST,
         CASE WHEN sqlc.arg(sort_order)::text = 'price_asc' THEN price.minimum END ASC NULLS LAST,
         CASE WHEN sqlc.arg(sort_order)::text = 'price_desc' THEN price.minimum END DESC NULLS LAST,
         p.created_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);
