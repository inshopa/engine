-- name: ReadOverview :one
WITH
clock AS (SELECT transaction_timestamp() AS as_of),
dates AS (SELECT as_of,(as_of AT TIME ZONE 'Asia/Tehran')::date AS today FROM clock),
owned_shop AS (SELECT sqlc.arg(shop_id)::uuid AS id),
scoped_orders AS MATERIALIZED (
 SELECT o.status,o.fulfillment_status,o.shipment_hold,o.created_at,
   (EXISTS(SELECT 1 FROM refund_requests r WHERE r.shop_id=o.shop_id AND r.order_id=o.id AND r.kind='cancellation' AND r.status='completed')
    OR COALESCE((SELECT COALESCE(sum(r.amount_irr),0) >= (SELECT c.amount_irr FROM verified_charges c WHERE c.attempt_id=o.accepted_payment_attempt_id)
                 FROM settled_refunds r WHERE r.payment_attempt_id=o.accepted_payment_attempt_id),false)) AS closed_after_payment
 FROM orders o JOIN owned_shop s ON s.id=o.shop_id
),
totals AS (
 SELECT count(*) AS total_orders,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status<>'delivered' AND NOT closed_after_payment) AS active_orders,
 count(*) FILTER(WHERE status='pending') AS pending_payment,
 count(*) FILTER(WHERE status='resolution') AS resolution_required,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status IN ('pending','processing') AND NOT shipment_hold AND NOT closed_after_payment) AS ready_to_prepare,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='shipped' AND NOT shipment_hold AND NOT closed_after_payment) AS awaiting_delivery,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status<>'delivered' AND shipment_hold AND NOT closed_after_payment) AS on_hold,
 count(*) FILTER(WHERE status='paid' AND closed_after_payment) AS closed_after_payment,
 count(*) FILTER(WHERE status='paid') AS paid,
 count(*) FILTER(WHERE status='cancelled') AS cancelled,
 count(*) FILTER(WHERE status='expired') AS expired,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='pending' AND NOT closed_after_payment) AS paid_pending,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='processing' AND NOT closed_after_payment) AS paid_processing,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='shipped' AND NOT closed_after_payment) AS paid_shipped,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='delivered' AND NOT closed_after_payment) AS paid_delivered
 FROM scoped_orders
),
daily_counts AS (
 SELECT (o.created_at AT TIME ZONE 'Asia/Tehran')::date AS day,count(*) AS orders_created,
        count(*) FILTER(WHERE o.status='paid') AS currently_paid_orders
 FROM scoped_orders o CROSS JOIN dates d
 WHERE o.created_at >= ((d.today-29)::timestamp AT TIME ZONE 'Asia/Tehran') AND o.created_at <= d.as_of
 GROUP BY (o.created_at AT TIME ZONE 'Asia/Tehran')::date
),
daily AS (
 SELECT jsonb_agg(jsonb_build_object('date',to_char(d.today-i,'YYYY-MM-DD'),'orders_created',COALESCE(c.orders_created,0),
     'currently_paid_orders',COALESCE(c.currently_paid_orders,0)) ORDER BY i DESC) AS buckets
 FROM dates d CROSS JOIN generate_series(0,29) AS i LEFT JOIN daily_counts c ON c.day=d.today-i
)
SELECT d.as_of::timestamptz AS generated_at,to_char(d.today-29,'YYYY-MM-DD')::text AS start_date,to_char(d.today,'YYYY-MM-DD')::text AS end_date,
 t.total_orders,t.active_orders,t.pending_payment,t.resolution_required,t.ready_to_prepare,t.awaiting_delivery,t.on_hold,t.closed_after_payment,
 t.paid,t.cancelled,t.expired,t.paid_pending,t.paid_processing,t.paid_shipped,t.paid_delivered,daily.buckets::jsonb AS daily_buckets
FROM owned_shop CROSS JOIN dates d CROSS JOIN totals t CROSS JOIN daily;

-- All history, ranking and drill-down stay inside one owned shop. Refunds are
-- independent ledger events: never join them into the sale-item aggregation.
-- name: ReportShopSales :one
WITH owned AS (
 SELECT sqlc.arg(shop_id)::uuid AS id
), sales AS MATERIALIZED (
 SELECT o.id,o.buyer_user_id,o.total_irr-o.shipping_irr AS sales_irr,p.verified_at
 FROM owned s JOIN orders o ON o.shop_id=s.id
 JOIN payment_attempts p ON p.id=o.accepted_payment_attempt_id AND p.order_id=o.id AND p.shop_id=s.id
 JOIN verified_charges c ON c.attempt_id=p.id AND c.order_id=o.id AND c.shop_id=s.id AND c.disposition='accepted'
 WHERE p.status='verified' AND p.provider_mode=ANY(sqlc.arg(modes)::text[]) AND p.verified_at IS NOT NULL
), first_purchase AS (
 SELECT buyer_user_id,min(verified_at) AS first_at FROM sales GROUP BY buyer_user_id
), window_sales AS MATERIALIZED (
 SELECT s.*,CASE WHEN f.first_at>=sqlc.arg(starts_at)::timestamptz THEN 'new' ELSE 'returning' END AS customer_group
 FROM sales s JOIN first_purchase f USING(buyer_user_id)
 WHERE s.verified_at>=sqlc.arg(starts_at)::timestamptz AND s.verified_at<sqlc.arg(ends_before)::timestamptz
), customers AS (
 SELECT buyer_user_id,customer_group FROM window_sales GROUP BY buyer_user_id,customer_group
), product_totals AS (
 SELECT i.product_id,(array_agg(i.title ORDER BY s.verified_at DESC,s.id,i.id))[1] AS title,
 sum(i.quantity*i.unit_price_irr)::bigint AS sales_irr,sum(i.quantity)::bigint AS quantity,count(DISTINCT s.id) AS orders
 FROM window_sales s JOIN order_items i ON i.order_id=s.id AND i.shop_id=(SELECT id FROM owned)
 GROUP BY i.product_id
), products AS (
 SELECT *,row_number() OVER(ORDER BY
 CASE WHEN sqlc.arg(sort_by)::text='quantity' THEN quantity ELSE sales_irr END DESC,product_id) AS position
 FROM product_totals
), returns AS MATERIALIZED (
 SELECT r.id,r.order_id,r.amount_irr,r.created_at AS recorded_at,c.disposition,
 COALESCE((SELECT sum(previous.amount_irr) FROM settled_refunds previous
 WHERE previous.payment_attempt_id=r.payment_attempt_id AND (previous.created_at,previous.id)<=(r.created_at,r.id)),0)>=c.amount_irr AS fully_returned
 FROM owned s JOIN settled_refunds r ON r.shop_id=s.id
 JOIN verified_charges c ON c.attempt_id=r.payment_attempt_id AND c.shop_id=s.id AND c.order_id=r.order_id
 JOIN payment_attempts p ON p.id=c.attempt_id AND p.provider_mode=ANY(sqlc.arg(modes)::text[])
 WHERE r.created_at>=sqlc.arg(starts_at)::timestamptz AND r.created_at<sqlc.arg(ends_before)::timestamptz
), refund_page AS (
 SELECT * FROM returns ORDER BY recorded_at DESC,id DESC LIMIT 10 OFFSET sqlc.arg(refunds_offset)::int
), order_page AS (
 SELECT s.id,s.verified_at,s.sales_irr,s.customer_group FROM window_sales s
 WHERE (sqlc.arg(product_id)::text='' OR EXISTS(SELECT 1 FROM order_items i WHERE i.order_id=s.id AND i.shop_id=(SELECT id FROM owned) AND i.product_id::text=sqlc.arg(product_id)))
 AND (sqlc.arg(customer_group)::text='' OR s.customer_group=sqlc.arg(customer_group))
 ORDER BY s.verified_at DESC,s.id DESC
), paged_orders AS (
 SELECT * FROM order_page LIMIT 10 OFFSET sqlc.arg(orders_offset)::int
)
SELECT jsonb_build_object(
 'summary',jsonb_build_object('sales_irr',COALESCE((SELECT sum(sales_irr) FROM window_sales),0),
   'orders',(SELECT count(*) FROM window_sales),'customers',(SELECT count(*) FROM customers),
   'refunds_irr',COALESCE((SELECT sum(amount_irr) FROM returns),0)),
 'customers',jsonb_build_object('new',(SELECT count(*) FROM customers WHERE customer_group='new'),
   'returning',(SELECT count(*) FROM customers WHERE customer_group='returning')),
 'products',jsonb_build_object('items',COALESCE((SELECT jsonb_agg(jsonb_build_object('product_id',product_id,'title',title,'sales_irr',sales_irr,'quantity',quantity,'orders',orders) ORDER BY position)
   FROM products WHERE position>sqlc.arg(products_offset)::int AND position<=sqlc.arg(products_offset)::int+10),'[]'::jsonb),
   'has_more',(SELECT count(*) FROM products)>sqlc.arg(products_offset)::int+10),
 'refunds',jsonb_build_object('items',COALESCE((SELECT jsonb_agg(to_jsonb(r) ORDER BY recorded_at DESC,id DESC) FROM refund_page r),'[]'::jsonb),
   'has_more',(SELECT count(*) FROM returns)>sqlc.arg(refunds_offset)::int+10),
 'orders',jsonb_build_object('items',COALESCE((SELECT jsonb_agg(to_jsonb(o) ORDER BY verified_at DESC,id DESC) FROM paged_orders o),'[]'::jsonb),
   'has_more',(SELECT count(*) FROM order_page)>sqlc.arg(orders_offset)::int+10)
)::jsonb AS payload FROM owned;
