package commercepg

import (
	"context"
	"database/sql"
	"time"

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

// Publish runs host subscribers exactly on first insertion, still in the
// caller's transaction. Subscribers may queue work but must not perform I/O
// outside the transaction. Propagate any error to roll back the occurrence.
func Publish(ctx context.Context, tx *sql.Tx, id, shop string, kind events.Kind, resource, occurrence, destination string, handlers ...func() error) error {
	fresh, err := Record(ctx, tx, id, shop, kind, resource, occurrence, destination)
	if err != nil || !fresh {
		return err
	}
	for _, handle := range handlers {
		if err := handle(); err != nil {
			return err
		}
	}
	return nil
}

// OnDigiDelivery is a transactional subscriber. Only the verified attempt
// that actually paid for this order may schedule a provider delivery.
func OnDigiDelivery(ctx context.Context, tx *sql.Tx, shop, order, attempt string, enqueue func(time.Time) error) func() error {
	return func() error {
		var mode string
		err := tx.QueryRowContext(ctx, `SELECT p.provider_mode FROM payment_attempts p
 JOIN orders o ON (o.shop_id,o.id,o.accepted_payment_attempt_id)=(p.shop_id,p.order_id,p.id)
 WHERE p.shop_id=$1 AND p.id=$2 AND p.order_id=$3 AND p.status='verified'`, shop, attempt, order).Scan(&mode)
		if err != nil || mode != "digipay" {
			return err
		}
		return enqueue(time.Now().UTC())
	}
}

func PublishDelivery(ctx context.Context, tx *sql.Tx, id, shop, order, attempt, destination string, schedule func(time.Time) error) error {
	return Publish(ctx, tx, id, shop, events.Delivered, order, order, destination, OnDigiDelivery(ctx, tx, shop, order, attempt, schedule))
}
