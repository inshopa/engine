// Package contracttest runs public payment contracts against a host adapter.
package contracttest

import (
	"database/sql"
	"errors"
	"net/http"
	"testing"

	p "inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/digipay"
	r "inshopa.ir/engine/providers/reconcile"
)

// Settled exercises the real settlement transaction after a confirmed purchase.
func Settled(t *testing.T, db *sql.DB, id string, apply func(p.Evidence) (bool, error)) {
	t.Helper()
	var v p.Evidence
	v.AttemptID = id
	if err := db.QueryRow("SELECT shop_id,order_id,provider_reference,expected_amount_irr FROM payment_attempts WHERE id=$1 AND status='verified'", id).Scan(&v.ShopID, &v.OrderID, &v.Reference, &v.Amount); err != nil {
		t.Fatal(err)
	}
	for _, test := range []string{"wrong-shop", "wrong-order", "wrong-reference", "wrong-amount", "late-unknown", "late-failure", "repeat-success"} {
		t.Run(test, func(t *testing.T) {
			e := v
			e.Outcome = "success"
			conflict := false
			switch test {
			case "wrong-shop":
				e.ShopID = "00000000-0000-4000-8000-000000000099"
				conflict = true
			case "wrong-order":
				e.OrderID = e.ShopID
				conflict = true
			case "wrong-reference":
				e.Reference += "9"
				conflict = true
			case "wrong-amount":
				e.Amount++
			case "late-unknown":
				e.Outcome = "unknown"
			case "late-failure":
				e.Outcome = "failed"
			}
			done, err := apply(e)
			if (err != nil) != conflict || test == "repeat-success" && !done {
				t.Fatalf("done=%t err=%v", done, err)
			}
			var ok bool
			err = db.QueryRow(`SELECT status='verified' AND provider_reference=$2
     AND (SELECT count(*) FROM verified_charges WHERE attempt_id=a.id AND amount_irr=$3)=1
     AND (SELECT count(*) FROM inventory_reservations r JOIN order_items i ON i.id=r.order_item_id AND i.shop_id=r.shop_id WHERE i.order_id=a.order_id AND i.shop_id=a.shop_id AND r.status='consumed')=1
     AND (SELECT count(*) FROM commerce_events WHERE resource_id=a.order_id AND kind='order.paid')=1
     FROM payment_attempts a WHERE id=$1`, id, v.Reference, v.Amount).Scan(&ok)
			if err != nil || !ok {
				t.Fatal("settlement changed", err)
			}
		})
	}
}

type blocked struct{ n int }

func (b *blocked) RoundTrip(*http.Request) (*http.Response, error) {
	b.n++
	return nil, errors.New("unexpected outbound request")
}

// Preflight counts even credential login calls as outbound I/O.
func Preflight(t *testing.T) {
	for _, test := range []string{"mobile", "http", "basket", "credentials", "mode", "ambiguous"} {
		t.Run(test, func(t *testing.T) {
			transport := new(blocked)
			m, _ := p.BuiltinMode("digipay")
			g := r.Account{Mode: m, Digi: digipay.Credentials{ClientID: "example", ClientSecret: "private", Username: "test", Password: "test"}}
			clients, release, err := g.Connect(transport)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			b := r.Basket{Phone: "+989120000000", Lines: []r.Line{{Product: "p", Variant: "v", Price: 10100, Quantity: 1}}}
			x := r.Execution{Account: g, Clients: clients, Attempt: r.Callback{Attempt: "a", Amount: 10100, Status: "initiating", Mode: m.Name}, Order: "o", URL: "https://shop.example/return", LoadBasket: func(string) (r.Basket, error) { return b, nil }}
			switch test {
			case "mobile":
				b.Phone = "123"
			case "http":
				x.URL = "http://shop.example/return"
			case "basket":
				b.Lines[0].Quantity = 2
			case "credentials":
				x.Account.Digi.Password = ""
			case "mode":
				x.Account.Mode.Test = true
			case "ambiguous":
				x.Attempt.Status = "unknown"
			}
			claims, saves := 0, 0
			_, err = x.Execute(t.Context(), p.Cycle{Claim: func() (bool, error) { claims++; return true, nil }, Save: func(v p.StartResult) error {
				saves++
				if v.State != p.NotStarted {
					t.Fatal(v.State)
				}
				return nil
			}})
			want := 1
			if test == "ambiguous" {
				want = 0
			}
			if err != nil || claims != want || saves != want || transport.n != 0 {
				t.Fatal(err, claims, saves, transport.n)
			}
		})
	}
}

// StoredDigiPreflight injects one invalid persisted input after checkout
// admission. The trigger lives only in each test's disposable schema.
func StoredDigiPreflight(t *testing.T, db *sql.DB, test string, start func(http.RoundTripper) string) {
	t.Helper()
	var setup, condition string
	switch test {
	case "mobile":
		setup = `CREATE FUNCTION corrupt_phone() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.buyer_snapshot=jsonb_set(NEW.buyer_snapshot,'{phone}','"123"');RETURN NEW;END $$;
 CREATE TRIGGER corrupt_phone BEFORE INSERT ON orders FOR EACH ROW EXECUTE FUNCTION corrupt_phone()`
		condition = "o.buyer_snapshot->>'phone'='123'"
	case "http":
		setup = `CREATE FUNCTION corrupt_url() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.callback_url='http://shop.example/return';RETURN NEW;END $$;
 CREATE TRIGGER corrupt_url BEFORE INSERT ON payment_attempts FOR EACH ROW EXECUTE FUNCTION corrupt_url()`
		condition = "a.callback_url='http://shop.example/return'"
	default:
		t.Fatal(test)
	}
	if _, err := db.Exec(setup); err != nil {
		t.Fatal(err)
	}
	transport := new(blocked)
	id := start(transport)
	var ok bool
	if err := db.QueryRow(`SELECT a.provider='digipay' AND a.status='failed' AND a.initiated_at IS NOT NULL AND a.provider_reference IS NULL AND NOT EXISTS(SELECT 1 FROM verified_charges WHERE attempt_id=a.id) AND `+condition+` FROM payment_attempts a JOIN orders o ON o.id=a.order_id WHERE a.id=$1`, id).Scan(&ok); err != nil || !ok || transport.n != 0 {
		t.Fatalf("failed attempt=%v outbound=%d err=%v", ok, transport.n, err)
	}
}
