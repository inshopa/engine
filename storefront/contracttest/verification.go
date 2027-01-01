package contracttest

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type verificationTransport func(*http.Request) (*http.Response, error)

func (f verificationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// ZibalVerification exercises the real provider codec across the return and worker paths.
func ZibalVerification(t *testing.T, db *sql.DB, amount int64, install func(http.RoundTripper), checkout func() map[string]any, callback, worker func(string)) {
	t.Helper()
	var starts, verifies, reads int
	var id string
	complete := false
	install(verificationTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/v1/request":
			starts++
			body = `{"result":100,"trackId":777777}`
		case "/v1/verify":
			verifies++
			body = `{"result":201}`
		case "/v1/inquiry":
			reads++
			body = `{"result":100,"status":1,"trackId":777777}`
			if complete {
				body = fmt.Sprintf(`{"result":100,"status":1,"orderId":%q,"trackId":777777,"amount":%d,"refNumber":999}`, id, amount)
			}
		default:
			return nil, fmt.Errorf("unexpected path %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	out := checkout()
	id, _ = out["attempt_id"].(string)
	if id == "" || starts != 1 {
		t.Fatalf("checkout starts=%d status=%v", starts, out["status"])
	}
	check := func(state string, n int) {
		t.Helper()
		var got string
		var charges, events int
		err := db.QueryRow(`SELECT status,(SELECT count(*) FROM verified_charges WHERE attempt_id=a.id),
 (SELECT count(*) FROM commerce_events WHERE shop_id=a.shop_id AND resource_id=a.order_id AND kind='order.paid')
 FROM payment_attempts a WHERE id=$1 AND expected_amount_irr=$2 AND provider_reference='777777'`, id, amount).Scan(&got, &charges, &events)
		if err != nil || got != state || charges != n || events != n {
			t.Fatalf("state=%s charges=%d events=%d err=%v calls=%d/%d/%d", got, charges, events, err, starts, verifies, reads)
		}
	}
	callback(id)
	check("unknown", 0)
	if replay := checkout(); replay["attempt_id"] != id || replay["payment_url"] != nil || replay["payment_form"] != nil {
		t.Fatal("ambiguous attempt exposed on replay")
	}
	complete = true
	worker(id)
	check("verified", 1)
	callback(id)
	worker(id)
	check("verified", 1)
	if starts != 1 || verifies != 2 || reads != 2 {
		t.Fatalf("start/verify/inquiry=%d/%d/%d", starts, verifies, reads)
	}
}

// PaymentReplay exercises the hosts' actual handlers and persisted jobs. The
// fixture owns the transport and credentials, not the accounting expectations.
func PaymentReplay(t *testing.T, db *sql.DB, id string, paid bool, replay func()) {
	t.Helper()
	for range 2 {
		replay()
		var status string
		var charges, events, unconsumed int
		err := db.QueryRow(`SELECT a.status,
 (SELECT count(*) FROM verified_charges c WHERE c.shop_id=a.shop_id AND c.attempt_id=a.id),
 (SELECT count(*) FROM commerce_events e WHERE e.shop_id=a.shop_id AND e.resource_id=a.order_id AND e.kind='order.paid'),
 (SELECT count(*) FROM order_items i WHERE i.shop_id=a.shop_id AND i.order_id=a.order_id AND NOT EXISTS
 (SELECT 1 FROM inventory_reservations r WHERE r.shop_id=i.shop_id AND r.order_item_id=i.id AND r.status='consumed' AND r.quantity=i.quantity))
 FROM payment_attempts a WHERE a.id=$1`, id).Scan(&status, &charges, &events, &unconsumed)
		if err != nil || paid && (status != "verified" || charges != 1 || events != 1 || unconsumed != 0) || !paid && (status != "unknown" || charges != 0 || events != 0) {
			t.Fatalf("replay paid=%t status=%s charges=%d events=%d unconsumed=%d err=%v", paid, status, charges, events, unconsumed, err)
		}
	}
}
