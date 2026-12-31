-- name: PaymentCreateAttempt :execrows
INSERT INTO payment_attempts(id,shop_id,order_id,provider,gateway_version_id,original_host,expected_amount_irr,idempotency_key,status,provider_mode,callback_url,domain_binding_id,bank_order_id) VALUES(sqlc.arg(attempt_id),sqlc.arg(shop_id),sqlc.arg(order_id),sqlc.arg(provider),sqlc.arg(gateway_id),sqlc.arg(original_host),sqlc.arg(amount_irr),sqlc.arg(idempotency_key),'initiating',sqlc.arg(provider_mode),sqlc.arg(callback_url),sqlc.arg(binding_id),CASE WHEN sqlc.arg(provider)::text IN ('sadad','parsian','pasargad','saman','behpardakht','irankish') THEN nextval('payment_attempt_bank_order_id_seq') END);

-- name: LockStartOrder :one
SELECT status,expires_at,total_irr FROM orders
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(order_id) FOR UPDATE;

-- name: LockStartAttempt :one
SELECT status,provider_mode,provider,provider_reference,digipay_ticket,redirect_url,expected_amount_irr,gateway_version_id
FROM payment_attempts WHERE shop_id=sqlc.arg(shop_id) AND order_id=sqlc.arg(order_id) AND id=sqlc.arg(attempt_id) FOR UPDATE;

-- name: SetStartStatus :execrows
UPDATE payment_attempts SET status=sqlc.arg(next_status),
 initiated_at=CASE WHEN sqlc.arg(next_status)::text='failed' THEN initiated_at ELSE COALESCE(initiated_at,now()) END
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(attempt_id) AND status=sqlc.arg(previous_status);

-- name: SaveStartReference :execrows
UPDATE payment_attempts SET provider_reference=sqlc.narg(reference),digipay_ticket=sqlc.narg(ticket),
 redirect_url=sqlc.narg(target),status=sqlc.arg(next_status)
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(attempt_id) AND status=sqlc.arg(previous_status);

-- name: SaveMellatReceipt :execrows
UPDATE payment_attempts SET mellat_sale_reference_id=sqlc.arg(receipt)::bigint
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(attempt_id) AND provider_mode='behpardakht'
 AND provider_reference=sqlc.arg(token) AND status IN ('pending','unknown')
 AND (mellat_sale_reference_id IS NULL OR mellat_sale_reference_id=sqlc.arg(receipt));
