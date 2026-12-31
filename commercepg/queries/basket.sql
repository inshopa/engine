-- name: PaymentBasket :many
SELECT o.buyer_snapshot,o.shipping_irr,i.product_id,i.variant_id,i.title,i.quantity,i.unit_price_irr,
 coalesce(o.quote_snapshot->'_gateway'->(i.product_id::text),'{}'::jsonb)::jsonb AS metadata
FROM orders o JOIN order_items i ON (i.shop_id,i.order_id)=(o.shop_id,o.id)
WHERE o.shop_id=sqlc.arg(shop_id) AND o.id=sqlc.arg(order_id)
ORDER BY i.id;
