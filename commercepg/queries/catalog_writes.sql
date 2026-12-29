-- name: CatalogCountProducts :one
SELECT count(*) FROM products WHERE shop_id=sqlc.arg(shop_id);

-- name: CatalogCreateProduct :one
INSERT INTO products(id,shop_id,title,description,content,status,featured_weight,digipay_brand,digipay_product_type,snapppay_category,snapppay_commission_type) VALUES(sqlc.arg(product_id),sqlc.arg(shop_id),sqlc.arg(title),sqlc.arg(description),sqlc.arg(content),sqlc.arg(status),sqlc.arg(featured_weight),sqlc.narg(digipay_brand),sqlc.narg(digipay_product_type),sqlc.narg(snapppay_category),sqlc.narg(snapppay_commission_type)) RETURNING id::text,shop_id::text,title,description,content,status,variant_mode,created_at,updated_at,featured_weight, digipay_brand, digipay_product_type, snapppay_category, snapppay_commission_type, seo_title, seo_description;

-- name: CatalogCreateSimpleVariant :one
INSERT INTO product_variants(id,shop_id,product_id,sku,combination_key,price_irr,stock_available) VALUES(sqlc.arg(variant_id),sqlc.arg(shop_id),sqlc.arg(product_id),sqlc.arg(sku),'default',sqlc.arg(price_irr),sqlc.arg(stock_available)) RETURNING id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at;

-- name: CatalogLockProduct :one
SELECT id::text,shop_id::text,title,description,content,status,variant_mode,created_at,updated_at,featured_weight, digipay_brand, digipay_product_type, snapppay_category, snapppay_commission_type, seo_title, seo_description FROM products WHERE shop_id::text=sqlc.arg(shop_id) AND id::text=sqlc.arg(product_id) FOR UPDATE;

-- name: CatalogHasActiveVariant :one
SELECT EXISTS(SELECT 1 FROM product_variants WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND status='active' AND ((combination_key='default')=(sqlc.arg(variant_mode)::text='simple')));

-- name: CatalogUpdateProduct :one
UPDATE products SET seo_title=sqlc.arg(seo_title),seo_description=sqlc.arg(seo_description),title=sqlc.arg(title),description=sqlc.arg(description),content=sqlc.arg(content),status=sqlc.arg(status),digipay_brand=sqlc.narg(digipay_brand),digipay_product_type=sqlc.narg(digipay_product_type),snapppay_category=sqlc.narg(snapppay_category),snapppay_commission_type=sqlc.narg(snapppay_commission_type),featured_weight=sqlc.arg(featured_weight),updated_at=now() WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(product_id) RETURNING id::text,shop_id::text,title,description,content,status,variant_mode,created_at,updated_at,featured_weight, digipay_brand, digipay_product_type, snapppay_category, snapppay_commission_type, seo_title, seo_description;

-- name: CatalogArchiveProduct :exec
UPDATE products SET status='archived',updated_at=now() WHERE shop_id::text=sqlc.arg(shop_id) AND id::text=sqlc.arg(product_id);

-- name: CatalogLockProductIdentity :one
SELECT id::text FROM products WHERE shop_id::text=sqlc.arg(shop_id) AND id::text=sqlc.arg(product_id) FOR UPDATE;

-- name: CatalogReadOptionCounts :one
SELECT (SELECT count(*) FROM product_options o WHERE o.shop_id=sqlc.arg(shop_id) AND o.product_id=sqlc.arg(product_id))::bigint AS option_count,(SELECT count(*) FROM variant_option_values a WHERE a.shop_id=sqlc.arg(shop_id) AND a.product_id=sqlc.arg(product_id))::bigint AS assignment_count;

-- name: CatalogCreateOption :exec
INSERT INTO product_options(id,shop_id,product_id,label,position) VALUES(sqlc.arg(option_id),sqlc.arg(shop_id),sqlc.arg(product_id),sqlc.arg(label),sqlc.arg(position));

-- name: CatalogRenameOption :execrows
UPDATE product_options SET label=sqlc.arg(label) WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND id::text=sqlc.arg(option_id);

-- name: CatalogCountOptionValues :one
SELECT count(*) FROM option_values WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND option_id=sqlc.arg(option_id);

-- name: CatalogCreateOptionValue :exec
INSERT INTO option_values(id,shop_id,product_id,option_id,label,position) VALUES(sqlc.arg(value_id),sqlc.arg(shop_id),sqlc.arg(product_id),sqlc.arg(option_id),sqlc.arg(label),sqlc.arg(position));

-- name: CatalogRenameOptionValue :execrows
UPDATE option_values SET label=sqlc.arg(label) WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND option_id=sqlc.arg(option_id) AND id::text=sqlc.arg(value_id);

-- name: CatalogSetChoicesMode :exec
UPDATE products SET variant_mode='choices',updated_at=now() WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(product_id);

-- name: CatalogArchiveDefaultVariant :exec
UPDATE product_variants SET status='archived',updated_at=now() WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND combination_key='default';

-- name: CatalogDraftWithoutVariants :exec
UPDATE products AS p SET status='draft',updated_at=now() WHERE p.shop_id=sqlc.arg(shop_id) AND p.id=sqlc.arg(product_id) AND NOT EXISTS(SELECT 1 FROM product_variants v WHERE v.shop_id=sqlc.arg(shop_id) AND v.product_id=sqlc.arg(product_id) AND v.status='active');

-- name: CatalogLockVariantMode :one
SELECT variant_mode FROM products WHERE shop_id::text=sqlc.arg(shop_id) AND id::text=sqlc.arg(product_id) FOR UPDATE;

-- name: CatalogReadVariantCounts :one
SELECT (SELECT count(*) FROM product_variants v WHERE v.shop_id=sqlc.arg(shop_id) AND v.product_id=sqlc.arg(product_id))::bigint AS variant_count,(SELECT count(*) FROM product_options o WHERE o.shop_id=sqlc.arg(shop_id) AND o.product_id=sqlc.arg(product_id))::bigint AS option_count;

-- name: CatalogOptionValueBelongs :one
SELECT EXISTS(SELECT 1 FROM option_values WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND option_id::text=sqlc.arg(option_id) AND id::text=sqlc.arg(value_id));

-- name: CatalogCombinationExists :one
SELECT EXISTS(SELECT 1 FROM product_variants WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND combination_key=sqlc.arg(combination_key));

-- name: CatalogCreateChoiceVariant :one
INSERT INTO product_variants(id,shop_id,product_id,sku,combination_key,price_irr,stock_available) VALUES(sqlc.arg(variant_id),sqlc.arg(shop_id),sqlc.arg(product_id),sqlc.arg(sku),sqlc.arg(combination_key),sqlc.arg(price_irr),sqlc.arg(stock_available)) RETURNING id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at;

-- name: CatalogAssignVariantValue :exec
INSERT INTO variant_option_values(shop_id,product_id,variant_id,option_id,value_id) VALUES(sqlc.arg(shop_id),sqlc.arg(product_id),sqlc.arg(variant_id),sqlc.arg(option_id),sqlc.arg(value_id));

-- name: CatalogLockVariant :one
SELECT id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at FROM product_variants WHERE shop_id::text=sqlc.arg(shop_id) AND product_id::text=sqlc.arg(product_id) AND id::text=sqlc.arg(variant_id) FOR UPDATE;

-- name: CatalogUpdateVariant :one
UPDATE product_variants SET sku=sqlc.arg(sku),price_irr=sqlc.arg(price_irr),stock_available=sqlc.arg(stock_available),status=sqlc.arg(status),updated_at=now() WHERE shop_id::text=sqlc.arg(shop_id) AND product_id::text=sqlc.arg(product_id) AND id=sqlc.arg(variant_id) RETURNING id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at;

-- name: CatalogArchiveVariant :execrows
UPDATE product_variants SET status='archived',updated_at=now() WHERE shop_id::text=sqlc.arg(shop_id) AND product_id::text=sqlc.arg(product_id) AND id::text=sqlc.arg(variant_id);

-- name: CatalogStockWithinCapacity :one
SELECT (sqlc.arg(available)::numeric <= sqlc.arg(maximum)::numeric-COALESCE(sum(CASE WHEN r.status='held' THEN r.quantity WHEN r.status='consumed' THEN i.quantity-i.restocked_quantity ELSE 0 END),0))::boolean AS safe FROM inventory_reservations r JOIN order_items i ON i.id=r.order_item_id AND i.shop_id=r.shop_id WHERE r.shop_id::text=sqlc.arg(shop_id) AND r.variant_id=sqlc.arg(variant_id);

-- name: CatalogReadSimpleConversion :one
SELECT request_hash,default_variant_id::text FROM product_simple_conversions WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND idempotency_key=sqlc.arg(idempotency_key);

-- name: CatalogReadConvertedVariant :one
SELECT id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at FROM product_variants WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND id=sqlc.arg(variant_id);

-- name: CatalogLockAllVariantIdentities :many
SELECT id FROM product_variants WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) ORDER BY id FOR UPDATE;

-- name: CatalogReadDefaultVariant :one
SELECT id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at FROM product_variants WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND combination_key='default';

-- name: CatalogCreateMissingDefault :one
INSERT INTO product_variants(id,shop_id,product_id,combination_key,price_irr,stock_available,status) VALUES(sqlc.arg(variant_id),sqlc.arg(shop_id),sqlc.arg(product_id),'default',0,0,'archived') RETURNING id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at;

-- name: CatalogArchiveChoiceVariants :exec
UPDATE product_variants SET status='archived',updated_at=now() WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND combination_key<>'default';

-- name: CatalogActivateDefaultVariant :one
UPDATE product_variants SET status='active',price_irr=sqlc.arg(price_irr),stock_available=sqlc.arg(stock_available),updated_at=now() WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(variant_id) RETURNING id::text,product_id::text,sku,combination_key,price_irr,stock_available,status,created_at,updated_at;

-- name: CatalogSetSimpleMode :one
UPDATE products SET variant_mode='simple',updated_at=now() WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(product_id) RETURNING id::text,shop_id::text,title,description,content,status,variant_mode,created_at,updated_at,featured_weight, digipay_brand, digipay_product_type, snapppay_category, snapppay_commission_type, seo_title, seo_description;

-- name: CatalogRecordSimpleConversion :exec
INSERT INTO product_simple_conversions(shop_id,product_id,idempotency_key,request_hash,default_variant_id) VALUES(sqlc.arg(shop_id),sqlc.arg(product_id),sqlc.arg(idempotency_key),sqlc.arg(request_hash),sqlc.arg(variant_id));

-- name: CatalogSetProductStatus :exec
UPDATE products SET status=sqlc.arg(status),updated_at=now() WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(product_id);

-- name: CatalogBulkSetVariantStock :execrows
UPDATE product_variants SET price_irr=sqlc.arg(price_irr),stock_available=sqlc.arg(stock_available),updated_at=now() WHERE shop_id=sqlc.arg(shop_id) AND product_id=sqlc.arg(product_id) AND id=sqlc.arg(variant_id);
