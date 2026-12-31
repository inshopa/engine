package commercepg

import (
	"context"
	"database/sql"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/events"
)

// Record must run inside the business transaction. An empty destination
// means the host handles the event locally (including its durable jobs).
// Occurrence is the order ID or the immutable low-stock episode event ID.
func Record(ctx context.Context, tx *sql.Tx, id, shop string, kind events.Kind, resource, occurrence, destination string) (bool, error) {
	n, err := dbquery.New(tx).RecordCommerceEvent(ctx, dbquery.RecordCommerceEventParams{
		ID: id, ShopID: shop, Kind: string(kind), ResourceID: resource, Occurrence: occurrence, Destination: destination,
	})
	return n == 1, err
}
