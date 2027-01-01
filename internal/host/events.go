package host

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/events"
)

var errLeaseLost = errors.New("event delivery lease superseded")

type EventDestination struct{ Endpoint, Secret string }

func (r *request) eventDestination() string {
	if endpoint := r.Config.Shops[r.shop].Events.Endpoint; endpoint != "" {
		return digest(endpoint)
	}
	return ""
}
func (r *request) record(ctx context.Context, shop string, kind events.Kind, resource, occurrence string, handlers ...func() error) error {
	return commercepg.Publish(ctx, r.tx, uuid(), shop, kind, resource, occurrence, r.eventDestination(), handlers...)
}

// A lease is committed before the HTTP call. A crash or lost response repeats
// the same event ID. A late worker cannot acknowledge a newer lease.
func (s *Server) deliverEvent(ctx context.Context, shop string, d EventDestination) error {
	event := events.Event{Shop: shop}
	var attempt int
	err := s.DB.QueryRowContext(ctx, `WITH next AS (
 SELECT id FROM commerce_events WHERE shop_id=shop_uuid($1) AND destination=$2 AND delivered_at IS NULL AND due_at<=now()
 ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE commerce_events e SET attempts=attempts+1,due_at=now()+interval '60 seconds'
 FROM next WHERE e.id=next.id RETURNING e.id,e.kind,e.resource_id,e.created_at,e.attempts`, shop, digest(d.Endpoint)).Scan(&event.ID, &event.Kind, &event.Resource, &event.Created, &attempt)
	if err != nil {
		return err
	}
	var ack struct {
		ID string `json:"id"`
	}
	err = signedExchange(ctx, d.Endpoint, d.Secret, "event.v1.", event, &ack)
	ok := err == nil && ack.ID == event.ID
	result, e := s.DB.ExecContext(ctx, `UPDATE commerce_events SET delivered_at=CASE WHEN $4 THEN now() END,
 due_at=now()+make_interval(secs=>$5) WHERE id=$1 AND shop_id=shop_uuid($2) AND attempts=$3 AND delivered_at IS NULL`, event.ID, shop, attempt, ok, events.Backoff(attempt).Seconds())
	if e != nil {
		return e
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return errLeaseLost
	}
	if !ok {
		return errors.New("event delivery not acknowledged")
	}
	return nil
}

func (s *Server) eventWorker(ctx context.Context, shop string, d EventDestination) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for range 16 {
				if err := s.deliverEvent(ctx, shop, d); err != nil {
					if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
						log.Printf("event delivery failed for shop %s (%T)", shop, err)
					}
					break
				}
			}
		}
	}
}
