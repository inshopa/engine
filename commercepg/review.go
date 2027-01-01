package commercepg

import (
	"context"
	"database/sql"
	"inshopa.ir/engine/commercepg/internal/dbquery"
)

// ReviewOperation latches a missing original credential. Only explicit
// operator review can release this exact attempt and operation.
func (s Store) ReviewOperation(ctx context.Context, shop, attempt, op, evidence string, available bool) (bool, error) {
	if !available {
		return true, s.q.HoldOperation(ctx, dbquery.HoldOperationParams{ShopID: shop, AttemptID: attempt, Operation: op, Evidence: evidence})
	}
	return s.q.OperationHeld(ctx, dbquery.OperationHeldParams{ShopID: shop, AttemptID: attempt, Operation: op})
}

// PaypingCandidate keeps an untrusted callback reference across failed I/O.
// An empty return must not replace a receipt. A reply is still independently
// checked against the attempt, amount and original payment code.
func (s Store) PaypingCandidate(ctx context.Context, shop, id, code string, n int64) (int64, error) {
	return s.q.RememberPayping(ctx, dbquery.RememberPaypingParams{ShopID: shop, AttemptID: id, Reference: code, Candidate: sql.NullInt64{Int64: n, Valid: n > 0}})
}
func (s Store) ForgetPayping(ctx context.Context, shop, id string, n int64) error {
	return s.q.ForgetPayping(ctx, dbquery.ForgetPaypingParams{ShopID: shop, AttemptID: id, Candidate: n})
}
