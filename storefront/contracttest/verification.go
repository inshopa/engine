package contracttest

import (
	"context"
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
func ZibalVerification(t *testing.T, db *sql.DB, amount int64, install func(http.RoundTripper), checkout func() map[string]any, callback func(string), worker func(string, bool), contend func(string)) string {
	t.Helper()
	var starts, verifies, reads int
	var id string
	phase := "incomplete"
	install(verificationTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/v1/request":
			starts++
			body = `{"result":100,"trackId":777777}`
		case "/v1/verify":
			verifies++
			if verifies == 1 {
				// The callback still owns its claim and is inside Verify.
				contend(id)
				var n int
				if err := db.QueryRow("SELECT count(*) FROM verified_charges WHERE attempt_id=$1", id).Scan(&n); err != nil || n != 0 || verifies != 1 {
					t.Fatal("concurrent verification", n, verifies, err)
				}
			}
			body = `{"result":201}`
		case "/v1/inquiry":
			reads++
			body = `{"result":100,"status":1,"trackId":777777}`
			switch phase {
			case "timeout":
				return nil, context.DeadlineExceeded
			case "amount", "attempt", "track", "complete":
				amt, order, track := amount, id, 777777
				switch phase {
				case "amount":
					amt++
				case "attempt":
					order = "another-order"
				case "track":
					track++
				}
				body = fmt.Sprintf(`{"result":100,"status":1,"orderId":%q,"trackId":%d,"amount":%d,"refNumber":999}`, order, track, amt)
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
		var charges, events, consumed int
		err := db.QueryRow(`SELECT status,(SELECT count(*) FROM verified_charges WHERE attempt_id=a.id),
 (SELECT count(*) FROM inventory_reservations r JOIN order_items i ON i.id=r.order_item_id AND i.shop_id=r.shop_id WHERE i.shop_id=a.shop_id AND i.order_id=a.order_id AND r.status='consumed'),
 (SELECT count(*) FROM commerce_events WHERE shop_id=a.shop_id AND resource_id=a.order_id AND kind='order.paid')
 FROM payment_attempts a WHERE id=$1 AND expected_amount_irr=$2 AND provider_reference='777777'`, id, amount).Scan(&got, &charges, &consumed, &events)
		if err != nil || got != state || charges != n || consumed != n || events != n {
			t.Fatalf("state=%s charges=%d events=%d err=%v calls=%d/%d/%d", got, charges, events, err, starts, verifies, reads)
		}
	}
	callback(id)
	check("unknown", 0)
	if replay := checkout(); replay["attempt_id"] != id || replay["payment_url"] != nil || replay["payment_form"] != nil {
		t.Fatal("ambiguous attempt exposed on replay")
	}
	for _, fault := range []string{"timeout", "amount", "attempt", "track"} {
		phase = fault
		t.Log("zibal/201/" + phase)
		worker(id, false)
		check("unknown", 0)
	}
	phase = "complete"
	worker(id, true)
	check("verified", 1)
	callback(id)
	worker(id, true)
	check("verified", 1)
	t.Logf("zibal starts=%d charges=1 consumed=1 paid=1 checks=%d reads=%d", starts, verifies, reads)
	if starts != 1 || verifies != 6 || reads != 6 {
		t.Fatalf("start/verify/inquiry=%d/%d/%d", starts, verifies, reads)
	}
	return id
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

// Calls counts financial operations independently of charge and event rows.
type Calls struct{ Start, Verify, Read, Settle, Rejected int }

func (c Calls) Expect(t *testing.T, name string, want Calls) {
	t.Helper()
	if c != want {
		t.Fatalf("%s calls %+v want %+v", name, c, want)
	}
	t.Logf("%s %+v", name, c)
}

// After a negative report a new receipt can be verified directly. Without
// one the merchant may report verified (15) or require verification (5).
func PaypingRecovery(t *testing.T, db *sql.DB, id string, receipt bool, paidReport int, calls func() Calls, deliver func(string), worker func()) {
	t.Helper()
	before := calls()
	before.Expect(t, "payping/report-10", Calls{Start: 1, Verify: 1, Read: 2})
	ref := ""
	want := before
	if receipt {
		ref = "456"
		want.Verify++
	} else {
		want.Read++
		if paidReport == 5 {
			want.Verify++
		} else if paidReport != 15 {
			t.Fatal(paidReport)
		}
	}
	deliver(ref)
	worker()
	PaymentReplay(t, db, id, true, func() { deliver(ref); worker() })
	calls().Expect(t, fmt.Sprintf("payping/receipt-%s/report-%d", ref, paidReport), want)
}

// A lost Settle must be resolved only by provider status, including a late
// VERIFY after a terminal REVERT. It never authorizes a second Settle.
func InstallmentRecovery(t *testing.T, db *sql.DB, id, provider string, run func(string, bool), counts func() Calls) {
	t.Helper()
	for i, s := range []struct {
		state, local string
		done         bool
	}{{"lost", "pending", false}, {"REVERT", "failed", true}, {"VERIFY", "failed", false}, {"SETTLE", "verified", true}, {"replay", "verified", true}} {
		if i > 0 {
			run(s.state, s.done)
		}
		var status string
		var charges, events int
		err := db.QueryRow(`SELECT status,(SELECT count(*) FROM verified_charges WHERE attempt_id=a.id),(SELECT count(*) FROM commerce_events WHERE resource_id=a.order_id AND shop_id=a.shop_id AND kind='order.paid') FROM payment_attempts a WHERE id=$1`, id).Scan(&status, &charges, &events)
		n := 0
		if s.local == "verified" {
			n = 1
		}
		if err != nil || status != s.local || charges != n || events != n {
			t.Fatalf("%s/%s state=%s charges=%d events=%d err=%v", provider, s.state, status, charges, events, err)
		}
		counts().Expect(t, provider+"/lost-settle/"+s.state, Calls{Start: 1, Read: min(i+1, 4), Verify: 1, Settle: 1})
	}
}

// VerifySequence owns the order and invariant checks. Fixtures only deliver
// the selected evidence via the host callback or a persisted job.
type Step struct {
	Name                    string
	Status                  string
	Verify, Inquiry, Settle int
}

func VerifySequence(t *testing.T, db *sql.DB, id, provider string, run func(string), counts func() Calls) {
	t.Helper()
	var plan []Step
	switch provider {
	case "parsian", "sadad":
		plan = []Step{{"invalid", "pending", 1, 0, 0}, {"confirmed", "verified", 2, 0, 0}}
	case "irankish", "pasargad":
		plan = []Step{{"lost", "pending", 1, 1, 0}, {"negative", "failed", 1, 2, 0}, {"confirmed", "verified", 1, 3, 0}}
	case "zarinpal":
		plan = []Step{{"negative", "failed", 0, 1, 0}, {"confirmed", "verified", 1, 2, 0}}
	case "behpardakht":
		plan = []Step{{"lost-settle", "pending", 1, 1, 1}, {"confirmed", "verified", 1, 1, 2}}
	case "digipay":
		plan = []Step{{"reject-first-retry-second", "pending", 1, 0, 0}, {"confirmed", "verified", 2, 0, 0}}
	default:
		t.Fatalf("unregistered verification scenario %s", provider)
	}
	var before string
	if err := db.QueryRow("SELECT status FROM payment_attempts WHERE id=$1", id).Scan(&before); err != nil || before != "pending" {
		t.Fatalf("%s before=%s %v", provider, before, err)
	}
	initial := counts()
	for _, step := range plan {
		run(step.Name)
		got := counts()
		got.Verify -= initial.Verify
		got.Read -= initial.Read
		got.Settle -= initial.Settle
		want := Calls{Start: 1, Verify: step.Verify, Read: step.Inquiry, Settle: step.Settle}
		if provider == "digipay" {
			got.Rejected -= initial.Rejected
			want.Read, want.Rejected = 0, 1
		}
		got.Expect(t, provider+"/"+step.Name+"/"+step.Status, want)
		var state string
		var charged, events int
		var receipt bool
		err := db.QueryRow(`SELECT a.status,a.mellat_sale_reference_id IS NOT NULL,(SELECT count(*) FROM verified_charges WHERE attempt_id=a.id),(SELECT count(*) FROM commerce_events WHERE shop_id=a.shop_id AND resource_id=a.order_id AND kind='order.paid') FROM payment_attempts a WHERE id=$1 AND provider=$2`, id, provider).Scan(&state, &receipt, &charged, &events)
		n := 0
		if step.Status == "verified" {
			n = 1
		}
		if err != nil || charged != n || events != n || state != step.Status || provider == "behpardakht" && !receipt {
			t.Fatalf("%s/%s status=%s charges=%d events=%d receipt=%v err=%v", provider, step.Name, state, charged, events, receipt, err)
		}
	}
}

// Closure and extra payments refer to distinct financial outcomes, but
// neither can generate a second paid event for the same order.
func LateCharge(t *testing.T, db *sql.DB, id, kind string, reconcile func()) {
	t.Helper()
	want, events := "accepted", 1
	switch kind {
	case "expired":
	case "cancelled":
		want = "cancelled"
		events = 0
	case "extra":
		want = "extra"
	default:
		t.Fatal(kind)
	}
	for range 2 {
		reconcile()
		var disposition string
		var charges, paid int
		err := db.QueryRow(`SELECT c.disposition,(SELECT count(*) FROM verified_charges WHERE order_id=a.order_id AND shop_id=a.shop_id),(SELECT count(*) FROM commerce_events WHERE resource_id=a.order_id AND shop_id=a.shop_id AND kind='order.paid') FROM payment_attempts a JOIN verified_charges c ON c.attempt_id=a.id AND c.shop_id=a.shop_id WHERE a.id=$1`, id).Scan(&disposition, &charges, &paid)
		n := 1
		if kind == "extra" {
			n = 2
		}
		if err != nil || disposition != want || charges != n || paid != events {
			t.Fatalf("%s disposition=%s charges=%d events=%d err=%v", kind, disposition, charges, paid, err)
		}
	}
	t.Log("late-charge/" + kind)
}
