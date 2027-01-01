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
UPDATE payment_attempts SET payping_candidates=CASE
    WHEN sqlc.arg(candidate)::bigint > 0 AND NOT sqlc.arg(candidate)::bigint = ANY(payping_candidates)
    THEN array_prepend(sqlc.arg(candidate)::bigint,payping_candidates)
    ELSE payping_candidates END
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(attempt_id) AND provider='payping'
AND provider_reference=sqlc.arg(reference)::text AND status IN ('pending','unknown','failed')
RETURNING payping_candidates;

-- name: ForgetPayping :exec
UPDATE payment_attempts SET payping_candidates=array_remove(payping_candidates,sqlc.arg(candidate)::bigint)
WHERE shop_id=sqlc.arg(shop_id) AND id=sqlc.arg(attempt_id) AND sqlc.arg(candidate)::bigint=ANY(payping_candidates);
