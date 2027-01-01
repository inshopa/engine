-- name: HoldOperation :exec
INSERT INTO payment_operation_reviews(shop_id,attempt_id,operation,evidence)
VALUES(sqlc.arg(shop_id),sqlc.arg(attempt_id),sqlc.arg(operation),sqlc.arg(evidence))
ON CONFLICT(shop_id,attempt_id,operation) DO UPDATE
SET reviewed_at=NULL, created_at=now(), evidence=excluded.evidence
WHERE payment_operation_reviews.reviewed_at IS NOT NULL;

-- name: OperationHeld :one
SELECT EXISTS(SELECT 1 FROM payment_operation_reviews
 WHERE shop_id=sqlc.arg(shop_id) AND attempt_id=sqlc.arg(attempt_id)
 AND operation=sqlc.arg(operation) AND reviewed_at IS NULL);

-- name: RememberPayping :one
UPDATE payment_attempts SET payping_candidate=coalesce(sqlc.narg(candidate)::bigint,payping_candidate)
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(attempt_id) AND provider='payping'
AND provider_reference=sqlc.arg(reference)::text AND status IN ('pending','unknown','failed')
RETURNING coalesce(payping_candidate,0)::bigint AS receipt;

-- name: ForgetPayping :exec
UPDATE payment_attempts SET payping_candidate=NULL
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(attempt_id) AND payping_candidate=sqlc.arg(candidate)::bigint;
