package host

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"inshopa.ir/engine/core/events"
	"inshopa.ir/engine/internal/database"
)

func TestEventOutbox(t *testing.T) {
	dsn := os.Getenv("ENGINE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated database")
	}
	ctx := t.Context()
	db, e := database.Open(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var name string
	if db.QueryRow("SELECT current_database()").Scan(&name) != nil || name != "inshopa_engine_test" {
		t.Fatal("requires isolated database")
	}
	if e = database.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	shop, other, order, secret := "shop-"+id(), uuid(), uuid(), id()+id()
	var sid string
	if e = db.QueryRow("INSERT INTO shops(id,name) VALUES($1,'events') RETURNING commerce_id", shop).Scan(&sid); e != nil {
		t.Fatal(e)
	}
	var seen sync.Map
	var effects, calls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var v events.Event
		if json.Unmarshal(raw, &v) != nil || v.Resource != order || v.Shop != shop || (v.Kind != events.Paid && v.Kind != events.Delivered) || mac(secret, "event.v1."+r.Header.Get("X-Engine-Time")+"."+string(raw)) != r.Header.Get("X-Engine-Signature") {
			w.WriteHeader(403)
			return
		}
		if _, duplicate := seen.LoadOrStore(v.ID, true); !duplicate {
			effects.Add(1)
		}
		switch calls.Add(1) {
		case 3:
			json.NewEncoder(w).Encode(object{"id": uuid()})
			return
		case 4:
			// A second worker took over the expired lease while this call was in flight.
			if _, err := db.Exec("UPDATE commerce_events SET attempts=attempts+1 WHERE shop_id=$1 AND id=$2", sid, v.ID); err != nil {
				t.Error(err)
			}
		case 1:
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(object{"id": v.ID})
	}))
	defer endpoint.Close()
	d := EventDestination{Endpoint: endpoint.URL, Secret: secret}
	s, e := New(db, Config{PublicURL: "http://localhost", Shops: map[string]Shop{shop: {Key: id() + id(), Events: d}}})
	if e != nil {
		t.Fatal(e)
	}
	r := request{Server: s, Request: httptest.NewRequest("POST", "/", nil), shop: shop}
	emit := func() error { return r.Paid(ctx, "", sid, order, uuid()) }
	aborted := errors.New("abort")
	if e = r.atomic(func() error {
		if e := emit(); e != nil {
			return e
		}
		return aborted
	}); e != aborted {
		t.Fatal(e)
	}
	empty := func(shop string, d EventDestination) {
		t.Helper()
		if e := s.deliverEvent(ctx, shop, d); !errors.Is(e, sql.ErrNoRows) {
			t.Fatal("unexpected delivery", e)
		}
	}
	empty(shop, d)
	if e = r.atomic(emit); e != nil {
		t.Fatal(e)
	}
	if e = r.atomic(emit); e != nil {
		t.Fatal(e)
	}
	if calls.Load() != 0 {
		t.Fatal("network inside transaction")
	}
	empty(other, d)
	empty(shop, EventDestination{Endpoint: endpoint.URL + "/changed", Secret: secret})
	if e = s.deliverEvent(ctx, shop, d); e == nil {
		t.Fatal("unacknowledged")
	}
	empty(shop, d)
	if _, e = db.Exec("UPDATE commerce_events SET due_at=now() WHERE shop_id=$1", sid); e != nil {
		t.Fatal(e)
	}
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			if err := s.deliverEvent(ctx, shop, d); err != nil && !errors.Is(err, sql.ErrNoRows) {
				t.Error(err)
			}
		})
	}
	group.Wait()
	empty(shop, d)
	if effects.Load() != 1 || calls.Load() != 2 {
		t.Fatal("delivery count", effects.Load(), calls.Load())
	}

	// This fixture has no order or payment. Exercise outbox subscriber
	// rollback and replay here. TestDigiRecovery covers a real fulfillment.
	abort := errors.New("subscriber failed")
	if err := r.atomic(func() error { return r.record(ctx, sid, events.Delivered, order, order, func() error { return abort }) }); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	empty(shop, d)
	subscribers := 0
	delivered := func() error {
		return r.record(ctx, sid, events.Delivered, order, order, func() error { subscribers++; return nil })
	}
	for range 2 {
		if err := r.atomic(delivered); err != nil {
			t.Fatal(err)
		}
	}
	if subscribers != 1 {
		t.Fatal("duplicate delivery subscriber")
	}
	if err := s.deliverEvent(ctx, shop, d); err == nil {
		t.Fatal("wrong acknowledgement accepted")
	}
	due := func() {
		t.Helper()
		if _, err := db.Exec("UPDATE commerce_events SET due_at=now() WHERE shop_id=$1 AND delivered_at IS NULL", sid); err != nil {
			t.Fatal(err)
		}
	}
	due()
	if err := s.deliverEvent(ctx, shop, d); !errors.Is(err, errLeaseLost) {
		t.Fatal("stale worker", err)
	}
	empty(shop, d)
	due()
	if err := s.deliverEvent(ctx, shop, d); err != nil {
		t.Fatal(err)
	}
	empty(shop, d)
	if effects.Load() != 2 || calls.Load() != 5 {
		t.Fatal("duplicate effects", effects.Load(), calls.Load())
	}
}
