package contracttest

import (
	"context"
	"database/sql"
	"fmt"
	"inshopa.ir/engine/commercepg"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

// RefreshFixture uses the actual host's buyer sessions, claim path and recovery policy.
type RefreshFixture struct {
	DB       *sql.DB
	Origin   string
	Leased   bool
	Install  func(http.RoundTripper)
	Checkout func() map[string]any
	Refresh  func(order string, other bool) int
	Bind     func(attempt, ref string) bool
	Hold     func(string) func()
	Move     func() func()
	Worker   func(string)
}

func BuyerRefresh(t *testing.T, f RefreshFixture) {
	var starts, verify, inquiry atomic.Int32
	phase := "mismatch"
	var aid string
	var amount int64
	f.Install(verificationTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/v1/request":
			starts.Add(1)
			return nil, context.DeadlineExceeded
		case "/v1/verify":
			if verify.Add(1) == 1 {
				f.Worker(aid)
			}
			body = `{"result":201}`
		case "/v1/inquiry":
			inquiry.Add(1)
			id, amt, status := aid, amount, 1
			switch phase {
			case "mismatch":
				id = "other"
			case "amount":
				amt++
			case "paid":
				status = 2
			}
			body = fmt.Sprintf(`{"result":100,"status":%d,"trackId":887701,"orderId":%q,"amount":%d,"refNumber":999}`, status, id, amt)
			if phase == "missing" {
				body = `{"result":100,"status":1}`
			}
		default:
			return nil, fmt.Errorf("unexpected request %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	result := f.Checkout()
	aid, _ = result["attempt_id"].(string)
	order, _ := result["order_id"].(string)
	var shop, buyer, origin string
	if err := f.DB.QueryRow(`SELECT a.shop_id,o.buyer_user_id,a.original_host,a.expected_amount_irr FROM payment_attempts a JOIN orders o ON o.id=a.order_id WHERE a.id=$1 AND a.order_id=$2 AND a.status='unknown'`, aid, order).Scan(&shop, &buyer, &origin, &amount); err != nil || origin != f.Origin {
		t.Fatal(err, origin)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.DB.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(v, i int32) {
		t.Helper()
		if starts.Load() != 1 || verify.Load() != v || inquiry.Load() != i {
			t.Fatalf("start/verify/inquiry=%d/%d/%d expected 1/%d/%d", starts.Load(), verify.Load(), inquiry.Load(), v, i)
		}
	}
	refresh := func() {
		t.Helper()
		if status := f.Refresh(order, false); status != 200 {
			t.Fatal("refresh", status)
		}
	}
	refresh()
	check(0, 0)
	for n, p := range []string{"mismatch", "amount", "missing", "paid"} {
		phase = p
		want := p == "paid" && !f.Leased
		if f.Bind(aid, "887701") != want {
			t.Fatal("manual", phase)
		}
		check(0, int32(n+1))
		var bound bool
		if err := f.DB.QueryRow("SELECT provider_reference IS NOT NULL FROM payment_attempts WHERE id=$1", aid).Scan(&bound); err != nil || bound != want {
			t.Fatal("binding", p, bound, err)
		}
	}
	phase = "verified"
	if !f.Bind(aid, "887701") {
		t.Fatal("verified reference")
	}
	check(0, 5)
	// Newer eligible attempts have no proof or no executable job. Shape the
	// fixture directly so that Retry's single-outstanding-attempt rule stands.
	for i, state := range []string{"pending", "unknown", "failed", "verified"} {
		exec(`INSERT INTO payment_attempts(id,shop_id,order_id,gateway_version_id,original_host,expected_amount_irr,idempotency_key,status,provider,provider_mode,callback_url,created_at,initiated_at)
   SELECT gen_random_uuid(),shop_id,order_id,gateway_version_id,original_host,expected_amount_irr,$2,$3,provider,provider_mode,callback_url,created_at+interval '1 second',now() FROM payment_attempts WHERE id=$1`, aid, fmt.Sprint("fixture-", i), state)
	}
	query := func(shop, buyer, host string) []commercepg.RefreshAttempt {
		t.Helper()
		rows, err := commercepg.New(f.DB).BuyerRefreshAttempts(context.Background(), shop, buyer, order, host)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	wrong := "11111111-1111-4111-8111-111111111111"
	rows := query(shop, buyer, origin)
	if len(rows) != 3 || rows[2].ID != aid || rows[0].ID <= rows[1].ID || len(query(wrong, buyer, origin))+len(query(shop, wrong, origin))+len(query(shop, buyer, "wrong.example")) != 0 {
		t.Fatal("selection", len(rows))
	}
	if status := f.Refresh(order, true); status != 404 {
		t.Fatal("buyer isolation", status)
	}
	restore := f.Move()
	refresh()
	check(0, 5)
	restore()
	release := f.Hold(aid)
	refresh()
	release()
	check(0, 5)
	PaymentReplay(t, f.DB, aid, true, refresh)
	check(1, 6)
}
