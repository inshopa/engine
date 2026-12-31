-- name: CommerceListOrders :many
SELECT o.id,o.shop_id,o.status,o.fulfillment_status,o.shipment_hold,o.total_irr,o.created_at,o.expires_at FROM orders o WHERE (sqlc.arg(buyer_id)::text='' OR o.buyer_user_id::text=sqlc.arg(buyer_id)) AND (sqlc.arg(shop_id)::text='' OR o.shop_id::text=sqlc.arg(shop_id)) ORDER BY o.created_at DESC,o.id DESC LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::bigint;

-- Optional JSON stays nullable UTF-8 bytes: database/sql accepts SQL NULL into []byte.
-- name: CommerceGetOrderView :one
SELECT o.id,o.shop_id,o.status,o.fulfillment_status,o.shipment_hold,o.tracking,o.total_irr,o.shipping_irr,o.accepted_payment_attempt_id,o.created_at,o.expires_at,o.buyer_snapshot,(o.quote_snapshot - '_gateway')::jsonb AS quote_snapshot FROM orders o WHERE o.id=sqlc.arg(order_id) AND (sqlc.arg(buyer_id)::text='' OR o.buyer_user_id::text=sqlc.arg(buyer_id)) AND (sqlc.arg(shop_id)::text='' OR o.shop_id::text=sqlc.arg(shop_id));
