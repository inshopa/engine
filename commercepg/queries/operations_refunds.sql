-- name: RefundRequestOrderLock :one
SELECT shop_id,accepted_payment_attempt_id,fulfillment_status FROM orders WHERE id=sqlc.arg(order_id) AND buyer_user_id=sqlc.arg(buyer_id) FOR UPDATE;

-- name: RefundRequestReplay :one
SELECT id,request_hash FROM refund_requests WHERE buyer_user_id=sqlc.arg(buyer_id) AND order_id=sqlc.arg(order_id) AND idempotency_key=sqlc.arg(key);

-- name: RefundRequestChargeLock :one
SELECT amount_irr FROM verified_charges WHERE attempt_id=sqlc.arg(attempt_id) AND order_id=sqlc.arg(order_id) AND shop_id=sqlc.arg(shop_id) FOR UPDATE;

-- name: RefundReturnedTotal :one
SELECT COALESCE(sum(amount_irr),0)::numeric FROM refund_outcomes WHERE payment_attempt_id=sqlc.arg(attempt_id);

-- name: RefundActiveRequest :one
SELECT EXISTS(SELECT 1 FROM refund_requests WHERE payment_attempt_id=sqlc.arg(attempt_id) AND status IN ('requested','approved'));

-- name: RefundCreateRequest :exec
INSERT INTO refund_requests(id,shop_id,order_id,payment_attempt_id,buyer_user_id,idempotency_key,request_hash,requested_amount_irr,reason,kind) VALUES(sqlc.arg(id),sqlc.arg(shop_id),sqlc.arg(order_id),sqlc.arg(attempt_id),sqlc.arg(buyer_id),sqlc.arg(key),sqlc.arg(hash),sqlc.arg(amount),sqlc.arg(reason),sqlc.arg(kind));

-- name: RefundHoldShipment :exec
UPDATE orders SET shipment_hold=true WHERE id=sqlc.arg(order_id);

-- name: RefundCreateWorkflow :one
INSERT INTO order_support_workflows(id,shop_id,order_id,refund_request_id) VALUES(sqlc.arg(id),sqlc.arg(shop_id),sqlc.arg(order_id),sqlc.arg(refund_id)) RETURNING response_due_at;

-- name: RefundBuyerOrder :one
SELECT shop_id FROM orders WHERE id=sqlc.arg(order_id) AND buyer_user_id=sqlc.arg(buyer_id);

-- name: RefundBuyerList :many
SELECT rr.id,rr.shop_id,rr.order_id,rr.payment_attempt_id,pa.provider,pa.provider_mode,rr.kind,rr.requested_amount_irr,rr.approved_amount_irr,rr.returned_amount_irr,rr.reason,rr.seller_response,rr.status,wf.submitted_at,wf.response_due_at,wf.escalation_due_at,wf.responded_at,wf.response_overdue_at,wf.escalated_at,wf.resolved_at FROM refund_requests rr JOIN payment_attempts pa ON pa.id=rr.payment_attempt_id JOIN order_support_workflows wf ON wf.refund_request_id=rr.id WHERE rr.order_id=sqlc.arg(order_id) AND rr.buyer_user_id=sqlc.arg(buyer_id) ORDER BY rr.created_at DESC,rr.id LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: RefundSellerList :many
SELECT rr.id,rr.shop_id,rr.order_id,rr.payment_attempt_id,pa.provider,pa.provider_mode,rr.kind,rr.requested_amount_irr,rr.approved_amount_irr,rr.returned_amount_irr,rr.reason,rr.seller_response,rr.status,wf.submitted_at,wf.response_due_at,wf.escalation_due_at,wf.responded_at,wf.response_overdue_at,wf.escalated_at,wf.resolved_at FROM refund_requests rr JOIN payment_attempts pa ON pa.id=rr.payment_attempt_id JOIN order_support_workflows wf ON wf.refund_request_id=rr.id WHERE rr.shop_id=sqlc.arg(shop_id) AND sqlc.arg(user_id)::text<>'' ORDER BY rr.created_at DESC,rr.id LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: RefundOrderID :one
SELECT order_id FROM refund_requests WHERE id=sqlc.arg(refund_id) AND shop_id=sqlc.arg(shop_id);

-- name: RefundAcceptedAttemptLock :one
SELECT accepted_payment_attempt_id FROM orders WHERE id=sqlc.arg(order_id) AND shop_id=sqlc.arg(shop_id) FOR UPDATE;

-- name: RefundRequestLock :one
SELECT payment_attempt_id,status,kind,requested_amount_irr,approved_amount_irr,returned_amount_irr FROM refund_requests WHERE id=sqlc.arg(refund_id) AND shop_id=sqlc.arg(shop_id) FOR UPDATE;

-- name: RefundOutcomeReplay :one
SELECT id,request_hash FROM refund_outcomes WHERE shop_id=sqlc.arg(shop_id) AND idempotency_key=sqlc.arg(key);

-- name: RefundOutcomeChargeLock :one
SELECT amount_irr,disposition FROM verified_charges WHERE attempt_id=sqlc.arg(attempt_id) AND shop_id=sqlc.arg(shop_id) AND order_id=sqlc.arg(order_id) FOR UPDATE;

-- name: RefundReturnedTotalForOutcome :one
SELECT COALESCE(sum(amount_irr),0)::numeric FROM refund_outcomes WHERE payment_attempt_id=sqlc.arg(attempt_id);

-- name: RefundReferenceExists :one
SELECT EXISTS(SELECT 1 FROM refund_outcomes WHERE shop_id=sqlc.arg(shop_id) AND external_namespace=sqlc.arg(namespace) AND external_reference=sqlc.arg(reference));

-- name: RefundCreateOutcome :execrows
INSERT INTO refund_outcomes(id,shop_id,order_id,refund_request_id,payment_attempt_id,actor_id,amount_irr,external_namespace,external_reference,idempotency_key,request_hash) VALUES(sqlc.arg(id),sqlc.arg(shop_id),sqlc.arg(order_id),sqlc.arg(refund_id),sqlc.arg(attempt_id),sqlc.arg(actor_id),sqlc.arg(amount),sqlc.arg(namespace),sqlc.arg(reference),sqlc.arg(key),sqlc.arg(hash)) ON CONFLICT DO NOTHING;

-- name: RefundItemLock :one
SELECT variant_id,quantity,restocked_quantity FROM order_items WHERE id=sqlc.arg(item_id) AND order_id=sqlc.arg(order_id) AND shop_id=sqlc.arg(shop_id) FOR UPDATE;

-- name: RefundConsumedQuantity :one
SELECT COALESCE(sum(quantity),0)::numeric FROM inventory_reservations WHERE order_item_id=sqlc.arg(item_id) AND shop_id=sqlc.arg(shop_id) AND status='consumed';

-- name: RefundIncrementItemRestocked :exec
UPDATE order_items SET restocked_quantity=restocked_quantity+sqlc.arg(quantity) WHERE id=sqlc.arg(item_id);

-- name: RefundRestockVariant :execrows
UPDATE product_variants SET stock_available=stock_available+sqlc.arg(quantity) WHERE id=sqlc.arg(variant_id) AND shop_id=sqlc.arg(shop_id) AND stock_available<=9223372036854775807-sqlc.arg(quantity);

-- name: RefundCreateStockAdjustment :exec
INSERT INTO refund_stock_adjustments(id,shop_id,order_id,outcome_id,order_item_id,variant_id,quantity) VALUES(sqlc.arg(id),sqlc.arg(shop_id),sqlc.arg(order_id),sqlc.arg(outcome_id),sqlc.arg(item_id),sqlc.arg(variant_id),sqlc.arg(quantity));

-- name: RefundUpdateRequest :exec
UPDATE refund_requests SET status=sqlc.arg(status),approved_amount_irr=sqlc.arg(approved),returned_amount_irr=sqlc.arg(returned),seller_response=sqlc.arg(response),updated_at=now() WHERE id=sqlc.arg(refund_id);

-- name: RefundRespondWorkflow :exec
UPDATE order_support_workflows SET responded_at=COALESCE(responded_at,now()),resolved_at=CASE WHEN sqlc.arg(returned)::bigint >= sqlc.arg(requested)::bigint THEN COALESCE(resolved_at,now()) ELSE resolved_at END WHERE refund_request_id=sqlc.arg(refund_id);

-- name: RefundRefreshShipmentHold :exec
UPDATE orders SET shipment_hold=EXISTS(SELECT 1 FROM refund_requests WHERE order_id=sqlc.arg(order_id) AND kind='cancellation' AND status IN ('requested','approved','completed')) WHERE id=sqlc.arg(order_id);

-- name: RefundWithdrawOrderLock :one
SELECT shop_id FROM orders WHERE id=sqlc.arg(order_id) AND buyer_user_id=sqlc.arg(buyer_id) FOR UPDATE;

-- name: RefundWithdrawRequestLock :one
SELECT kind,status FROM refund_requests WHERE id=sqlc.arg(refund_id) AND order_id=sqlc.arg(order_id) FOR UPDATE;

-- name: RefundWithdrawRequest :exec
UPDATE refund_requests SET status='withdrawn',updated_at=now() WHERE id=sqlc.arg(refund_id);

-- name: RefundResolveWorkflow :exec
UPDATE order_support_workflows SET resolved_at=COALESCE(resolved_at,now()) WHERE refund_request_id=sqlc.arg(refund_id);

-- name: RefundShopDetail :one
SELECT rr.id,rr.shop_id,rr.order_id,rr.payment_attempt_id,pa.provider,pa.provider_mode,rr.kind,rr.requested_amount_irr,rr.approved_amount_irr,rr.returned_amount_irr,rr.reason,rr.seller_response,rr.status,wf.submitted_at,wf.response_due_at,wf.escalation_due_at,wf.responded_at,wf.response_overdue_at,wf.escalated_at,wf.resolved_at FROM refund_requests rr JOIN payment_attempts pa ON pa.id=rr.payment_attempt_id JOIN order_support_workflows wf ON wf.refund_request_id=rr.id WHERE rr.id=sqlc.arg(refund_id) AND rr.shop_id=sqlc.arg(shop_id);

-- name: MarkRefundOverdue :exec
UPDATE order_support_workflows
SET response_overdue_at=now()
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(workflow_id)
 AND responded_at IS NULL AND resolved_at IS NULL AND response_overdue_at IS NULL AND response_due_at<=now();
