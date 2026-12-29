-- name: StockAlertList :many
SELECT v.id AS variant_id,v.stock_available,ru.threshold,COALESCE(ru.enabled,false)::boolean AS enabled FROM product_variants v JOIN products p ON p.id=v.product_id AND p.shop_id=v.shop_id LEFT JOIN stock_alert_rules ru ON ru.shop_id=v.shop_id AND ru.variant_id=v.id WHERE v.shop_id::text=$1 AND v.product_id::text=$2 AND v.status='active' AND ((v.combination_key='default')=(p.variant_mode='simple')) ORDER BY v.created_at,v.id;

-- name: StockAlertLockVariant :one
SELECT v.id FROM product_variants v JOIN products p ON p.id=v.product_id AND p.shop_id=v.shop_id WHERE v.shop_id::text=$1 AND v.product_id::text=$2 AND v.id::text=$3 AND v.status='active' AND ((v.combination_key='default')=(p.variant_mode='simple')) FOR UPDATE OF v;

-- name: StockAlertUpsertRule :exec
INSERT INTO stock_alert_rules(shop_id,variant_id,threshold,enabled) VALUES($1,$2,$3,$4) ON CONFLICT(shop_id,variant_id) DO UPDATE SET threshold=EXCLUDED.threshold,enabled=EXCLUDED.enabled,is_low=CASE WHEN EXCLUDED.enabled THEN stock_alert_rules.is_low ELSE false END,updated_at=now();

-- name: StockAlertUpdateEpisode :exec
UPDATE stock_alert_rules SET is_low=$3,episode=$4,updated_at=now() WHERE shop_id=$1 AND variant_id=$2;

-- name: StockAlertInsertEvent :one
INSERT INTO stock_alert_events(id,shop_id,variant_id,episode,available,threshold) VALUES($1,$2,$3,$4,$5,$6) RETURNING created_at;
