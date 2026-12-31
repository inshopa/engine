package host

import (
	"context"
	"database/sql"
)

type localBuyer struct {
	id, commerceID string
	verified       bool
}

// Both auth and storefront handlers use the same shop, origin and expiry
// checks. Repeat them under lock before changing buyer or commerce state.
func (r *request) lookupBuyer(ctx context.Context, token string, tx *sql.Tx) (localBuyer, error) {
	var b localBuyer
	if token == "" {
		return b, unauthorized
	}
	query := `SELECT b.id,b.commerce_id,b.verified FROM engine.sessions s
 JOIN engine.buyers b ON b.shop=s.shop AND b.id=s.buyer
 WHERE s.shop=$1 AND s.digest=$2 AND s.expires>now() AND b.shop_id=coalesce(nullif($5, '')::uuid,shop_uuid($1))
 AND coalesce(s.storefront_link,'')=$3 AND coalesce(s.storefront_host,'')=$4`
	read := r.DB.QueryRowContext
	if tx != nil {
		read = tx.QueryRowContext
		query += " FOR UPDATE OF b,s"
	}
	err := read(ctx, query, r.shop, digest(token), r.linkID(), r.buyerHost(), r.scope).Scan(&b.id, &b.commerceID, &b.verified)
	if err == sql.ErrNoRows {
		return localBuyer{}, unauthorized
	}
	return b, err
}

func (r *request) confirmBuyer(ctx context.Context, token string, want localBuyer) error {
	current, err := r.lookupBuyer(ctx, token, r.tx)
	if err != nil {
		return err
	}
	if current != want {
		return unauthorized
	}
	return nil
}
