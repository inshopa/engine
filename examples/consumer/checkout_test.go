// A separate module intentionally restricted to public Engine imports.
package consumer

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"inshopa.ir/engine/providers/digipay"
	"net/http"

	shared "inshopa.ir/engine/providers/reconcile/contracttest"
	"io"
	"net/url"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"
	pg "inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/commercepg/migrations"
	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/events"
	"inshopa.ir/engine/core/inventory"
	"inshopa.ir/engine/core/orders"
	p "inshopa.ir/engine/core/payments"
	r "inshopa.ir/engine/providers/reconcile"
	"inshopa.ir/engine/providers/zibal"
)

const shop = "00000000-0000-4000-8000-000000000001"
const user = "00000000-0000-4000-8000-000000000002"
const version = "00000000-0000-4000-8000-000000000003"
const target = "https://shop.example/return"

type store struct {
	pg.Store
	tx   *sql.Tx
	mode string
}

func (s store) NewID() string {
	var id [16]byte
	rand.Read(id[:])
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
func (store) Now() time.Time                                { return time.Now() }
func (store) Enabled(context.Context, string) error         { return nil }
func (store) Open(context.Context, string) error            { return nil }
func (store) City(a, b string) bool                         { return a == "a" && b == "b" }
func (store) Phone(context.Context, string) (string, error) { return "+989120000000", nil }
func (store) Labels(context.Context, string, string, string) (map[string]string, error) {
	return nil, nil
}
func (store) Changed(context.Context, string) error { return nil }
func (s store) Reserve(ctx context.Context, sid, v string, n int64) (int64, error) {
	return inventory.Reserve(ctx, s, sid, v, n)
}
func (store) Capture(context.Context, string, string) error          { return nil }
func (store) ExpireAt(context.Context, string, time.Time) error      { return nil }
func (store) HasPaymentMethod(context.Context, string) (bool, error) { return true, nil }
func (s store) Gateway(_ context.Context, _, method string, n int64) (string, error) {
	m, err := r.SelectMethod([]r.Method{{Provider: s.mode, Mode: s.mode, ID: version}}, method, func(_ int, k, _ string) error { return fmt.Errorf("%s", k) })
	if err != nil {
		return "", err
	}
	if !r.AcceptsAmount(m.Mode, n) {
		return "", fmt.Errorf("amount refused")
	}
	return m.ID, nil
}
func (s store) Attempt(ctx context.Context, sid, oid, g string, n int64, key string) (string, error) {
	id := s.NewID()
	return id, s.CreateAttempt(ctx, pg.Attempt{AttemptID: id, ShopID: sid, OrderID: oid, Provider: s.mode, ProviderMode: s.mode, GatewayID: g, OriginalHost: "shop.example", AmountIrr: n, IdempotencyKey: key, CallbackUrl: target})
}
func (s store) Release(ctx context.Context, id string) error { return inventory.Release(ctx, s, id) }
func (s store) Reacquire(ctx context.Context, id string) (bool, error) {
	return inventory.Reacquire(ctx, s, id)
}
func (s store) Paid(ctx context.Context, sid, oid, _ string) error {
	return pg.Publish(ctx, s.tx, s.NewID(), sid, events.Paid, oid, oid, "")
}
func (store) Verified(context.Context, string, string, string, int64) error { return nil }
func (store) Resolution(context.Context, string, string) error {
	return fmt.Errorf("unexpected resolution")
}

type fixture struct {
	reject func(string) error
	*testing.T
	db   *sql.DB
	mode string
	key  pg.PaymentKey
	dsn  string
}

func (f fixture) within(ctx context.Context, fn func(store) error) error {
	tx, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = fn(store{pg.New(tx), tx, f.mode}); e != nil {
		return e
	}
	return tx.Commit()
}
func (f fixture) must(e error) {
	f.Helper()
	if e != nil {
		f.Fatal(e)
	}
}
func purchase(t *testing.T, mode string) fixture { return preparePurchase(t, mode).place() }
func preparePurchase(t *testing.T, mode string) fixture {
	dsn := os.Getenv("ENGINE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("requires disposable ENGINE_TEST_DATABASE_URL")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/inshopa_engine_test" {
		t.Fatal("requires local Engine test database")
	}
	var nonce [8]byte
	rand.Read(nonce[:])
	schema := fmt.Sprintf("consumer_%x", nonce)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	dsn = u.String()
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	f := fixture{T: t, db: db, mode: mode, dsn: dsn}
	// Every test owns a test-private copy of the public baseline.
	_, e = db.Exec("CREATE SCHEMA " + schema + ";" + migrations.Baseline())
	f.must(e)
	_, e = db.Exec(`INSERT INTO products(id,shop_id,title,status) VALUES($1,$1,'Book','published')`, shop)
	f.must(e)
	for _, q := range []string{
		"INSERT INTO product_variants(id,shop_id,product_id,combination_key,price_irr,stock_available) VALUES($1,$1,$1,'default',10000,3)",
		"INSERT INTO shipping_settings VALUES($1,'a','b','iran',100,200)",
		"INSERT INTO carts(id,user_id,shop_id) VALUES($1,'" + user + "',$1)",
		"INSERT INTO cart_items VALUES($1,$1,$1,$1,1)"} {
		_, e = db.Exec(q, shop)
		f.must(e)
	}
	return f
}
func (f fixture) place() fixture {
	t, mode := f.T, f.mode
	ctx := t.Context()
	var quote orders.Quote
	f.must(f.within(ctx, func(s store) error {
		var err error
		quote, err = orders.Calculate(ctx, s, user, shop, orders.Destination{FullName: "Sample Buyer", Address: "A long address", ProvinceID: "a", CityID: "b", PostalCode: "1234567890"})
		if err != nil {
			return err
		}
		return orders.Save(ctx, s, user, &quote)
	}))
	for _, replay := range []bool{false, true} {
		result, err := core.Run(ctx, f.within, func(ctx context.Context, s store) (orders.Result, error) {
			return orders.Place(ctx, s, orders.Purchase{Buyer: user, Shop: shop, Key: "purchase-1", QuoteID: quote.ID, PaymentMethod: mode})
		})
		f.must(err)
		k := pg.PaymentKey{ShopID: shop, OrderID: result.OrderID, AttemptID: result.AttemptID}
		if result.Replayed != replay || k.AttemptID == "" || replay && k != f.key {
			t.Fatal(result)
		}
		f.key = k
	}
	return f
}

// Simulate dequeue in a fresh executor. Only the persisted job ID and
// connection configuration survive. No order, reference or version is copied.
func restart(t *testing.T, dsn, attempt string) fixture {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := fixture{T: t, db: db, dsn: dsn}
	var gateway string
	f.must(db.QueryRow("SELECT shop_id,order_id,id,provider_mode,gateway_version_id FROM payment_attempts WHERE id=$1", attempt).Scan(&f.key.ShopID, &f.key.OrderID, &f.key.AttemptID, &f.mode, &gateway))
	if gateway != version || f.key.ShopID != shop {
		t.Fatal("unapproved stored gateway")
	}
	return f
}
func (f fixture) load() r.Callback {
	var a r.Callback
	f.must(f.db.QueryRow("SELECT id,provider_mode,status,expected_amount_irr,coalesce(provider_reference,''),coalesce(bank_order_id,0),coalesce(mellat_sale_reference_id,0) FROM payment_attempts WHERE id=$1", f.key.AttemptID).Scan(&a.Attempt, &a.Mode, &a.Status, &a.Amount, &a.Reference, &a.BankOrder, &a.Receipt))
	return a
}
func (f fixture) run(g r.Account, clients r.Clients, candidates []url.Values) error {
	ctx := f.Context()
	a := f.load()
	if g.Mode.Name == "" {
		g.Mode = mustMode(f.T, a.Mode)
	}
	var callback string
	f.must(f.db.QueryRow("SELECT callback_url FROM payment_attempts WHERE shop_id=$1 AND id=$2", shop, a.Attempt).Scan(&callback))
	x := r.Execution{Shop: shop, Account: g, Clients: clients, Attempt: a, Order: f.key.OrderID, URL: callback}
	x.Receipts.Candidates = candidates
	x.Receipts.Reject = f.reject
	claim := func() (bool, error) {
		return core.Run(ctx, f.within, func(ctx context.Context, s store) (bool, error) {
			return pg.ClaimStart(ctx, s.tx, f.key, version, a.Amount, false, func() (bool, error) { return true, nil })
		})
	}
	_, err := pg.New(f.db).ExecutePayment(ctx, x, p.Cycle{Claim: claim,
		Save: func(v p.StartResult) error {
			return f.within(ctx, func(s store) error { _, err := pg.SaveStart(ctx, s.tx, f.key, v, false); return err })
		},
		Apply: func(v p.Evidence) (bool, error) {
			return core.Settle(ctx, v, f.within)
		},
	})
	return err
}
func (f fixture) assert(state string, starts, paid int) {
	f.Helper()
	var charges, consumed, events, stock int
	f.must(f.db.QueryRow("SELECT (SELECT count(*) FROM verified_charges),(SELECT count(*) FROM inventory_reservations WHERE status='consumed'),(SELECT count(*) FROM commerce_events WHERE kind='order.paid'),(SELECT stock_available FROM product_variants)").Scan(&charges, &consumed, &events, &stock))
	f.Logf("%s starts=%d charges=%d consumed=%d paid=%d", f.mode, starts, charges, consumed, events)
	if f.load().Status != state || starts != 1 || charges != paid || consumed != paid || events != paid || stock != 2 {
		f.Fatal("unexpected persisted outcome", f.load().Status, stock)
	}
}

type zibalFake struct{ starts, checks int }

func (z *zibalFake) Request(_ context.Context, in zibal.RequestInput) (zibal.RequestResult, error) {
	z.starts++
	if in.AmountIRR != 10100 {
		return zibal.RequestResult{}, fmt.Errorf("wrong amount")
	}
	return zibal.RequestResult{State: zibal.StatePending, TrackID: 77}, nil
}
func (z *zibalFake) Verify(_ context.Context, in zibal.Payment) (zibal.Evidence, error) {
	z.checks++
	if z.checks == 1 {
		return zibal.Evidence{VerifyResult: 201}, io.ErrUnexpectedEOF
	}
	return zibal.Evidence{State: zibal.StateVerified, Status: 1, StatusKnown: true, TrackID: 77, OrderID: in.OrderID, AmountIRR: 10100}, nil
}
func TestGatewayModes(t *testing.T) {
	shared.GatewayModes(t, func(t *testing.T, provider string, test bool) (string, string) {
		m, ok := p.ResolveMode(provider, test, false)
		if !ok {
			return "", ""
		}
		saved, ok := p.BuiltinMode(m.Name)
		if !ok || saved != m {
			t.Fatal("mode did not round trip")
		}
		return m.Name, saved.Name
	})
	shared.Preflight(t)
}
func TestZibal(t *testing.T) {
	f := purchase(t, "zibal")
	z := new(zibalFake)
	run := func() error {
		return f.run(r.Account{BankCredentials: r.BankCredentials{Merchant: "merchant"}}, r.Clients{Zibal: z}, nil)
	}
	f.must(run())
	f.assert("pending", z.starts, 0)
	f.must(f.load().Run("GET", url.Values{}, nil, r.CallbackHost{Check: func(r.ReturnEvidence) error { return run() }}))
	f.assert("unknown", z.starts, 0)
	f = restart(t, f.dsn, f.key.AttemptID)
	f.must(run())
	f.must(run())
	f.assert("verified", z.starts, 1)
	shared.Settled(t, f.db, f.key.AttemptID, func(v p.Evidence) (bool, error) { return core.Settle(t.Context(), v, f.within) })
	if z.checks != 2 {
		t.Fatal(z.checks)
	}
}

func TestRetryUsesPurchaseSnapshot(t *testing.T) {
	f := purchase(t, "zibal")
	ctx := t.Context()
	_, err := f.db.Exec("UPDATE payment_attempts SET status='failed'; UPDATE product_variants SET price_irr=20000")
	f.must(err)
	var previous string
	for range 2 {
		id, err := core.Run(ctx, f.within, func(ctx context.Context, s store) (string, error) {
			return orders.RetryPayment(ctx, s, orders.Buyer{UserID: user, ShopID: shop, PhoneVerified: true}, f.key.OrderID, "retry-key", "zibal")
		})
		f.must(err)
		if id == "" || id == f.key.AttemptID || previous != "" && id != previous {
			t.Fatal("retry replay")
		}
		previous = id
	}
	var attempts, held, stock int
	f.must(f.db.QueryRow("SELECT (SELECT count(*) FROM payment_attempts WHERE expected_amount_irr=10100),(SELECT count(*) FROM inventory_reservations WHERE status='held'),(SELECT stock_available FROM product_variants)").Scan(&attempts, &held, &stock))
	if attempts != 2 || held != 1 || stock != 2 {
		t.Fatal(attempts, held, stock)
	}
}

func TestStoredDigiPreflight(t *testing.T) {
	for _, name := range []string{"mobile", "http"} {
		t.Run(name, func(t *testing.T) {
			f := preparePurchase(t, "digipay")
			shared.StoredDigiPreflight(t, f.db, name, func(rt http.RoundTripper) string {
				f = f.place()
				g := r.Account{Mode: mustMode(t, f.mode), Digi: digipay.Credentials{ClientID: "example", ClientSecret: "private", Username: "test", Password: "test"}}
				clients, release, err := g.Connect(rt)
				f.must(err)
				defer release()
				f.must(f.run(g, clients, nil))
				return f.key.AttemptID
			})
		})
	}
}
