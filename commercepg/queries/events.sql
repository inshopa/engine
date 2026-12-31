-- name: RecordCommerceEvent :execrows
INSERT INTO commerce_events(id, shop_id, kind, resource_id, occurrence, destination, delivered_at)
VALUES (sqlc.arg(id), sqlc.arg(shop_id), sqlc.arg(kind), sqlc.arg(resource_id),
        sqlc.arg(occurrence), sqlc.arg(destination), CASE WHEN sqlc.arg(destination)::text='' THEN now() END)
ON CONFLICT(shop_id, kind, occurrence) DO NOTHING;
