-- name: CommerceCreateCart :exec
INSERT INTO carts(id,user_id,shop_id) VALUES(sqlc.arg(cart_id),sqlc.arg(user_id),sqlc.arg(shop_id)) ON CONFLICT(user_id,shop_id) DO NOTHING;

-- name: CommerceLockCart :one
SELECT id FROM carts WHERE user_id=sqlc.arg(user_id) AND shop_id=sqlc.arg(shop_id) FOR UPDATE;

-- name: CommerceListCarts :many
SELECT id,shop_id,revision,updated_at FROM carts WHERE user_id=sqlc.arg(user_id) AND (sqlc.arg(shop_id)::text='' OR shop_id::text=sqlc.arg(shop_id)) ORDER BY updated_at DESC LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::bigint;

-- name: CommerceGetCart :one
SELECT id,revision FROM carts WHERE user_id=sqlc.arg(user_id) AND shop_id=sqlc.arg(shop_id);

-- name: CommerceListCartItems :many
SELECT i.variant_id,i.product_id,i.quantity,v.price_irr,v.stock_available,p.title,(CASE WHEN ((v.combination_key='default')=(p.variant_mode='simple')) THEN v.status ELSE 'archived' END)::text AS variant_status,p.status AS product_status FROM cart_items i JOIN product_variants v ON v.id=i.variant_id JOIN products p ON p.id=i.product_id WHERE i.cart_id=sqlc.arg(cart_id) ORDER BY i.variant_id;

-- name: CommerceClearCart :exec
DELETE FROM cart_items WHERE cart_id=sqlc.arg(cart_id);

-- name: CommerceRemoveCartItem :exec
DELETE FROM cart_items WHERE cart_id=sqlc.arg(cart_id) AND variant_id=sqlc.arg(variant_id);

-- name: CommerceGetPurchasableVariantProduct :one
SELECT v.product_id FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.id=sqlc.arg(variant_id) AND v.shop_id=sqlc.arg(shop_id) AND v.status='active' AND p.status='published' AND ((v.combination_key='default')=(p.variant_mode='simple'));

-- name: CommerceSetCartItem :exec
INSERT INTO cart_items(shop_id,cart_id,product_id,variant_id,quantity) VALUES(sqlc.arg(shop_id),sqlc.arg(cart_id),sqlc.arg(product_id),sqlc.arg(variant_id),sqlc.arg(quantity)) ON CONFLICT(cart_id,variant_id) DO UPDATE SET quantity=excluded.quantity;

-- name: CommerceAdvanceCart :exec
UPDATE carts SET revision=revision+1,updated_at=now() WHERE id=sqlc.arg(cart_id);

-- name: CommerceReadShipping :one
SELECT origin_province,origin_city,coverage,local_fee_irr,other_fee_irr FROM shipping_settings WHERE shop_id=sqlc.arg(shop_id);

-- name: CommerceListQuoteItems :many
SELECT i.product_id,i.variant_id,i.quantity,v.price_irr,v.stock_available,p.title,COALESCE(v.sku,'')::text AS sku,(CASE WHEN ((v.combination_key='default')=(p.variant_mode='simple')) THEN v.status ELSE 'archived' END)::text AS variant_status,p.status AS product_status FROM cart_items i JOIN product_variants v ON v.id=i.variant_id AND v.shop_id=i.shop_id JOIN products p ON p.id=i.product_id AND p.shop_id=i.shop_id WHERE i.cart_id=sqlc.arg(cart_id) ORDER BY i.variant_id;

-- name: CommerceSaveQuote :exec
INSERT INTO checkout_quotes(id,user_id,shop_id,fingerprint,snapshot,expires_at) VALUES(sqlc.arg(quote_id),sqlc.arg(user_id),sqlc.arg(shop_id),sqlc.arg(fingerprint),sqlc.arg(snapshot),sqlc.arg(expires_at));

-- name: CommerceGetIdempotentOrder :one
SELECT id,request_hash FROM orders WHERE buyer_user_id=sqlc.arg(user_id) AND shop_id=sqlc.arg(shop_id) AND checkout_idempotency_key=sqlc.arg(idempotency_key);

-- name: CommerceGetFirstAttempt :one
SELECT id FROM payment_attempts WHERE order_id=sqlc.arg(order_id) ORDER BY created_at LIMIT 1;

-- name: CommerceGetCheckoutQuote :one
SELECT snapshot,fingerprint,expires_at FROM checkout_quotes WHERE id=sqlc.arg(quote_id) AND user_id=sqlc.arg(user_id) AND shop_id=sqlc.arg(shop_id);

-- name: CommerceCreateOrder :exec
INSERT INTO orders(id,shop_id,buyer_user_id,checkout_idempotency_key,request_hash,quote_id,buyer_snapshot,quote_snapshot,total_irr,shipping_irr,created_at,expires_at) VALUES(sqlc.arg(order_id),sqlc.arg(shop_id),sqlc.arg(user_id),sqlc.arg(idempotency_key),sqlc.arg(request_hash),sqlc.arg(quote_id),sqlc.arg(buyer_snapshot),sqlc.arg(quote_snapshot)::jsonb || jsonb_build_object('_gateway',(
 SELECT jsonb_object_agg(p.id,jsonb_build_object('brand',p.digipay_brand,'type',p.digipay_product_type,'category',p.snapppay_category,'commission',p.snapppay_commission_type))
 FROM products p WHERE p.shop_id=sqlc.arg(shop_id) AND p.id IN
 (SELECT (jsonb_array_elements(sqlc.arg(quote_snapshot)::jsonb->'items')->>'product_id')::uuid)
)),sqlc.arg(total_irr),sqlc.arg(shipping_irr),sqlc.arg(created_at),sqlc.arg(expires_at));

-- name: CommerceReserveVariantStock :execrows
UPDATE product_variants AS v SET stock_available=v.stock_available-sqlc.arg(quantity) WHERE v.id=sqlc.arg(variant_id) AND v.shop_id=sqlc.arg(shop_id) AND v.stock_available>=sqlc.arg(quantity) AND v.status='active' AND ((v.combination_key='default')=(SELECT p.variant_mode='simple' FROM products p WHERE p.id=v.product_id AND p.shop_id=v.shop_id));

-- name: CommerceCreateOrderItem :exec
INSERT INTO order_items(id,shop_id,order_id,product_id,variant_id,quantity,unit_price_irr,title,sku,options) VALUES(sqlc.arg(item_id),sqlc.arg(shop_id),sqlc.arg(order_id),sqlc.arg(product_id),sqlc.arg(variant_id),sqlc.arg(quantity),sqlc.arg(unit_price_irr),sqlc.arg(title),sqlc.arg(sku),sqlc.arg(options));

-- name: CommerceCreateReservation :exec
INSERT INTO inventory_reservations(id,shop_id,order_item_id,variant_id,quantity,expires_at,status) VALUES(sqlc.arg(reservation_id),sqlc.arg(shop_id),sqlc.arg(item_id),sqlc.arg(variant_id),sqlc.arg(quantity),sqlc.arg(expires_at),'held');

-- name: CommerceLockBuyerOrderForRetry :one
SELECT shop_id,status,expires_at,total_irr FROM orders WHERE id=sqlc.arg(order_id) AND buyer_user_id=sqlc.arg(user_id) FOR UPDATE;

-- name: PaymentFindRetryAttempt :one
SELECT id,provider FROM payment_attempts WHERE order_id=sqlc.arg(order_id) AND idempotency_key=sqlc.arg(idempotency_key);

-- name: PaymentLastAttemptProvider :one
SELECT provider FROM payment_attempts WHERE order_id=sqlc.arg(order_id) ORDER BY created_at DESC,id DESC LIMIT 1;

-- name: PaymentHasUnfailedAttempt :one
SELECT EXISTS(SELECT 1 FROM payment_attempts WHERE order_id=sqlc.arg(order_id) AND status<>'failed');

-- name: CommerceReservationsHeld :one
SELECT (count(*)>0 AND bool_and(status='held'))::boolean AS held FROM inventory_reservations WHERE order_item_id IN(SELECT id FROM order_items WHERE order_id=sqlc.arg(order_id));

-- name: CommerceLockBuyerOrderForCancel :one
SELECT shop_id,status FROM orders WHERE id=sqlc.arg(order_id) AND buyer_user_id=sqlc.arg(user_id) FOR UPDATE;

-- name: CommerceCancelOrder :exec
WITH closed AS (UPDATE orders SET status='cancelled' WHERE orders.id=sqlc.arg(order_id) RETURNING orders.shop_id,orders.id)
UPDATE payment_attempts a SET status='failed' FROM closed c
WHERE (a.shop_id,a.order_id)=(c.shop_id,c.id) AND a.status='initiating';

-- name: CommerceLockHeldReservations :many
SELECT r.id,r.variant_id,r.quantity FROM inventory_reservations r JOIN order_items i ON i.id=r.order_item_id WHERE i.order_id=sqlc.arg(order_id) AND r.status='held' ORDER BY r.variant_id FOR UPDATE OF r;

-- name: CommerceReleaseVariantStock :execrows
UPDATE product_variants SET stock_available=stock_available+sqlc.arg(quantity) WHERE id=sqlc.arg(variant_id);

-- name: CommerceReleaseReservation :exec
UPDATE inventory_reservations SET status='released' WHERE id=sqlc.arg(reservation_id);

-- name: PaymentListOrderAttempts :many
SELECT id,status,provider,provider_mode,verified_at,expected_amount_irr FROM payment_attempts WHERE order_id=sqlc.arg(order_id) ORDER BY created_at,id;

-- name: PaymentListOrderCharges :many
SELECT c.id,c.attempt_id,c.amount_irr,c.disposition,c.provider,p.provider_mode
FROM verified_charges c JOIN payment_attempts p ON p.id=c.attempt_id WHERE c.order_id=sqlc.arg(order_id) ORDER BY c.created_at;

-- name: CommerceListOrderItems :many
SELECT id,product_id,variant_id,quantity,unit_price_irr,title,sku,options,restocked_quantity FROM order_items WHERE order_id=sqlc.arg(order_id) ORDER BY id;

-- name: CommerceLockFulfillmentOrder :one
SELECT status,fulfillment_status,accepted_payment_attempt_id,shipment_hold,tracking FROM orders WHERE id=sqlc.arg(order_id) AND shop_id=sqlc.arg(shop_id) FOR UPDATE;

-- name: CommerceIsFullyRefunded :one
SELECT (COALESCE((SELECT sum(amount_irr) FROM refund_outcomes WHERE payment_attempt_id=sqlc.arg(attempt_id)),0)>=(SELECT amount_irr FROM verified_charges WHERE attempt_id=sqlc.arg(attempt_id)))::boolean AS fully_refunded;

-- name: CommerceSetFulfillment :exec
UPDATE orders SET fulfillment_status=sqlc.arg(fulfillment_status),tracking=sqlc.arg(tracking) WHERE id=sqlc.arg(order_id);

-- name: PaymentReadAttemptOrder :one
SELECT order_id FROM payment_attempts WHERE id=sqlc.arg(attempt_id);

-- name: PaymentLockAttemptAmount :one
SELECT status,expected_amount_irr,provider_reference,provider FROM payment_attempts WHERE id=sqlc.arg(attempt_id) FOR UPDATE;

-- name: PaymentChargeRecorded :one
SELECT EXISTS(SELECT 1 FROM verified_charges WHERE attempt_id=sqlc.arg(attempt_id));

-- name: PaymentMarkFailedReference :exec
UPDATE payment_attempts SET status='failed',provider_reference=sqlc.arg(reference) WHERE id=sqlc.arg(attempt_id) AND status<>'verified';

-- name: PaymentMarkUnknown :exec
UPDATE payment_attempts SET status='unknown' WHERE id=sqlc.arg(attempt_id) AND status='pending';

-- name: CommerceExpireOrder :exec
WITH closed AS (UPDATE orders SET status='expired' WHERE orders.id=sqlc.arg(order_id) RETURNING orders.shop_id,orders.id)
UPDATE payment_attempts a SET status='failed' FROM closed c
WHERE (a.shop_id,a.order_id)=(c.shop_id,c.id) AND a.status='initiating';

-- name: PaymentMarkVerified :exec
UPDATE payment_attempts SET status='verified', provider_reference=sqlc.arg(reference), verified_at=now(),
    saman_ref_num=CASE WHEN provider='saman' AND provider_mode='mock' THEN 'mock-saman-receipt-' || id::text ELSE saman_ref_num END
WHERE id=sqlc.arg(attempt_id);

-- name: PaymentCreateVerifiedCharge :exec
INSERT INTO verified_charges(id,shop_id,order_id,attempt_id,provider,provider_reference,amount_irr,disposition)
SELECT sqlc.arg(charge_id),p.shop_id,p.order_id,p.id,p.provider,p.provider_reference,sqlc.arg(amount_irr),sqlc.arg(disposition)
FROM payment_attempts p WHERE p.id=sqlc.arg(attempt_id);

-- name: CommerceConsumeReservations :exec
UPDATE inventory_reservations SET status='consumed' WHERE order_item_id IN(SELECT id FROM order_items WHERE order_id=sqlc.arg(order_id));

-- name: CommerceAcceptPayment :exec
UPDATE orders SET status='paid',accepted_payment_attempt_id=sqlc.arg(attempt_id) WHERE id=sqlc.arg(order_id);

-- name: CommerceMarkResolution :exec
UPDATE orders SET status='resolution' WHERE id=sqlc.arg(order_id);

-- name: PaymentLockReacquisitionItems :many
SELECT i.variant_id,i.quantity,v.stock_available FROM order_items i JOIN product_variants v ON v.id=i.variant_id AND v.shop_id=i.shop_id WHERE i.order_id=sqlc.arg(order_id) ORDER BY i.variant_id FOR UPDATE OF v;

-- name: PaymentReacquireVariantStock :execrows
UPDATE product_variants SET stock_available=stock_available-sqlc.arg(quantity) WHERE id=sqlc.arg(variant_id);

-- name: ShopWriteUpdateShipping1 :exec
INSERT INTO shipping_settings(shop_id,origin_province,origin_city,coverage,local_fee_irr,other_fee_irr) VALUES(sqlc.arg(shop_id),sqlc.arg(origin_province),sqlc.arg(origin_city),sqlc.arg(coverage),sqlc.arg(local_fee_irr),sqlc.arg(other_fee_irr)) ON CONFLICT(shop_id) DO UPDATE SET origin_province=EXCLUDED.origin_province,origin_city=EXCLUDED.origin_city,coverage=EXCLUDED.coverage,local_fee_irr=EXCLUDED.local_fee_irr,other_fee_irr=EXCLUDED.other_fee_irr,updated_at=now();

-- name: PaymentCancellationAttempt :one
SELECT id,provider FROM payment_attempts
WHERE shop_id=sqlc.arg(shop_id) AND order_id=sqlc.arg(order_id)
ORDER BY created_at DESC,id DESC LIMIT 1;

-- name: PaymentBuyerRefresh :many
SELECT p.id,p.provider_mode,p.provider_reference,p.mellat_sale_reference_id
FROM payment_attempts p JOIN orders o ON o.id=p.order_id AND o.shop_id=p.shop_id
WHERE o.id=sqlc.arg(order_id) AND o.buyer_user_id=sqlc.arg(buyer_id)
  AND (sqlc.arg(shop_id)::text='' OR o.shop_id::text=sqlc.arg(shop_id))
  AND p.original_host=sqlc.arg(original_host) AND p.status IN ('pending','unknown')
ORDER BY p.created_at DESC,p.id DESC;

-- name: CheckoutResult :one
SELECT a.status,a.provider_reference,o.expires_at,a.provider,a.provider_mode,a.redirect_url,
 o.status AS order_status, (o.status='pending' AND a.status='pending' AND o.expires_at>now())::boolean AS payable
FROM orders o JOIN payment_attempts a ON (a.shop_id,a.order_id)=(o.shop_id,o.id)
WHERE o.id=sqlc.arg(order_id) AND a.id=sqlc.arg(attempt_id)
 AND o.buyer_user_id=sqlc.arg(buyer_id)
 AND (sqlc.arg(shop_id)::text='' OR o.shop_id::text=sqlc.arg(shop_id));

-- name: LockVerificationOrder :one
SELECT status,shop_id,accepted_payment_attempt_id,expires_at FROM orders
WHERE id=sqlc.arg(order_id) AND (sqlc.arg(shop_id)::text='' OR shop_id::text=sqlc.arg(shop_id))
FOR UPDATE;
