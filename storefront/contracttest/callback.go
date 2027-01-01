package contracttest

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// CallbackBoundary runs before a valid callback (including after a candidate
// was already queued). No malformed return should spend a gateway call.
func CallbackBoundary(t *testing.T, db *sql.DB, aid, provider string, send func(url.Values) int, calls func() Calls) {
	t.Helper()
	var status, token string
	var amount, bank int64
	if err := db.QueryRow(`SELECT status,coalesce(provider_reference,''),expected_amount_irr,coalesce(bank_order_id,0) FROM payment_attempts WHERE id=$1`, aid).Scan(&status, &token, &amount, &bank); err != nil || status != "pending" {
		t.Fatal(status, err)
	}
	cases := []struct {
		name     string
		fields   url.Values
		accepted bool
	}{}
	add := func(name string, v url.Values, ok bool) {
		cases = append(cases, struct {
			name     string
			fields   url.Values
			accepted bool
		}{name, v, ok})
	}
	switch provider {
	case "behpardakht":
		add("empty", url.Values{}, true)
		add("failed", url.Values{"ResCode": {"17"}}, true)
		add("missing", url.Values{"SaleOrderId": {fmt.Sprint(bank)}}, false)
		add("failed-wrong-order", url.Values{"ResCode": {"17"}, "SaleOrderId": {fmt.Sprint(bank + 1)}}, false)
		add("conflicting-token", url.Values{"RefId": {token + "1"}, "SaleOrderId": {fmt.Sprint(bank)}, "SaleReferenceId": {"123"}, "ResCode": {"0"}}, false)
		add("repeated", url.Values{"RefId": {token}, "SaleOrderId": {fmt.Sprint(bank)}, "SaleReferenceId": {"123", "124"}, "ResCode": {"0"}}, false)
	case "digipay":
		add("empty", url.Values{}, true)
		add("failed", url.Values{"result": {"FAILED"}}, true)
		add("wrong-amount", url.Values{"result": {"SUCCESS"}, "providerId": {aid}, "amount": {fmt.Sprint(amount + 1)}, "type": {"13"}, "trackingCode": {"123456789"}}, false)
		add("wrong-owner", url.Values{"result": {"SUCCESS"}, "providerId": {"other"}, "amount": {fmt.Sprint(amount)}, "type": {"13"}, "trackingCode": {"123456789"}}, false)
	case "snapppay":
		add("empty", url.Values{}, false)
		add("wrong-transaction", url.Values{"state": {"OK"}, "amount": {fmt.Sprint(amount)}, "transactionId": {"unrelated"}}, false)
	}
	initial := calls()
	for _, tc := range cases {
		t.Run(provider+"-return-"+tc.name, func(t *testing.T) {
			code := send(tc.fields)
			if tc.accepted && code != 200 || !tc.accepted && (code < 400 || code >= 500) {
				t.Fatal(code)
			}
			var clean bool
			if err := db.QueryRow(`SELECT status='pending' AND mellat_sale_reference_id IS NULL AND NOT EXISTS(SELECT 1 FROM verified_charges WHERE attempt_id=$1) FROM payment_attempts WHERE id=$1`, aid).Scan(&clean); err != nil || !clean {
				t.Fatal(clean, err)
			}
			calls().Expect(t, tc.name, initial)
		})
	}
}

func WalletReceipts(t *testing.T, db *sql.DB, aid, payload, ref string, amount int64, send func(payload, currency, ref string, amount int64) int) {
	t.Helper()
	for _, bad := range []struct {
		payload, currency, receipt string
		amount                     int64
	}{
		{payload, "IRR", ref, amount + 1}, {payload, "USD", ref, amount}, {payload + "x", "IRR", ref, amount}, {payload, "IRR", " " + ref, amount},
	} {
		if code := send(bad.payload, bad.currency, bad.receipt, bad.amount); code < 400 || code >= 500 {
			t.Fatal("wallet invalid receipt", code)
		}
	}
	var status string
	if err := db.QueryRow("SELECT status FROM payment_attempts WHERE id=$1", aid).Scan(&status); err != nil || status != "pending" {
		t.Fatal(status, err)
	}
	PaymentReplay(t, db, aid, true, func() {
		if code := send(payload, "IRR", ref, amount); code != 200 {
			t.Fatal("wallet replay", code)
		}
	})
	if code := send(payload, "IRR", ref+"-second", amount); code < 400 || code >= 500 {
		t.Fatal("wallet changed receipt", code)
	}
}

// Three receipts arrive before the token. The first is inconclusive, the
// second rejected, the third confirmed. Lost settlement must not lose proof.
func MellatCandidates(t *testing.T, db *sql.DB, id string, send func(url.Values) int, run func(), resume func(), calls func() Calls) {
	t.Helper()
	run()
	calls().Expect(t, "lost-settlement", Calls{Start: 1, Verify: 3, Read: 1, Settle: 1})
	var receipt int64
	if err := db.QueryRow("SELECT mellat_sale_reference_id FROM payment_attempts WHERE id=$1 AND status='pending'", id).Scan(&receipt); err != nil || receipt != 123456 {
		t.Fatal(receipt, err)
	}
	for _, v := range []url.Values{{"ResCode": {"bad"}}, {"ResCode": {"17"}, "SaleReferenceId": {"123455"}}} {
		if code := send(v); code != 400 {
			t.Fatalf("invalid input reached settlement: %d", code)
		}
	}
	calls().Expect(t, "after-bad-return", Calls{Start: 1, Verify: 3, Read: 1, Settle: 1})
	resume()
	PaymentReplay(t, db, id, true, func() {
		if send(url.Values{}) != 200 || send(url.Values{"ResCode": {"17"}}) != 200 {
			t.Fatal("valid replay")
		}
	})
	calls().Expect(t, "confirmed", Calls{Start: 1, Verify: 3, Read: 1, Settle: 2})
}

func WalletHeld(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	var ok bool
	if err := db.QueryRow(`SELECT status='pending' AND NOT EXISTS(SELECT 1 FROM verified_charges WHERE attempt_id=a.id)
 AND EXISTS(SELECT 1 FROM payment_operation_reviews WHERE attempt_id=a.id AND operation='bale' AND evidence='held-receipt' AND reviewed_at IS NULL)
 FROM payment_attempts a WHERE id=$1`, id).Scan(&ok); err != nil || !ok {
		t.Fatal("wallet review", ok, err)
	}
	var shop string
	if err := db.QueryRow("SELECT shop_id FROM payment_attempts WHERE id=$1", id).Scan(&shop); err != nil {
		t.Fatal(err)
	}
	Review(t, db, shop, id, "bale")
}

// PaypingProbe returns actual wire responses. Only call six contradicts
// candidate 789. Incomplete successes leave both candidates recoverable.
func PaypingProbe(t *testing.T, call int, id int64, code, attempt string, toman int64) (*http.Response, error) {
	t.Helper()
	want := []int64{456, 789, 456, 789, 456, 789, 456}
	if call < 1 || call > len(want) || want[call-1] != id {
		t.Fatalf("Verify #%d unexpected receipt %d", call, id)
	}
	var body string
	switch call {
	case 1, 5:
		return nil, context.DeadlineExceeded
	case 2:
		body = "{}"
	case 3:
		body = "null"
	case 4:
		body = fmt.Sprintf(`{"code":%q,"clientRefId":%q,"amount":%d}`, code, attempt, toman)
	case 6, 7:
		if call == 6 {
			toman++
		}
		body = fmt.Sprintf(`{"paymentRefId":%d,"code":%q,"clientRefId":%q,"amount":%d}`, id, code, attempt, toman)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func LostPayping(t *testing.T, db *sql.DB, id string, send func(string), work func(), counts func() Calls) {
	t.Helper()
	for i, receipt := range []string{"456", "789", ""} {
		send(receipt)
		counts().Expect(t, "lost PayPing", Calls{Start: 1, Verify: 2*i + 1, Read: i + 1})
		var kept bool
		expected := "{789,456}"
		if i == 0 {
			expected = "{456}"
		}
		if err := db.QueryRow("SELECT payping_candidates=$2::bigint[] AND status='pending' AND NOT EXISTS(SELECT 1 FROM verified_charges WHERE attempt_id=$1) FROM payment_attempts WHERE id=$1", id, expected).Scan(&kept); err != nil || !kept {
			t.Fatal("lost receipts", kept, err)
		}
	}
	work()
	PaymentReplay(t, db, id, true, func() { send("") })
	var kept bool
	if err := db.QueryRow("SELECT payping_candidates=ARRAY[456]::bigint[] AND status='verified' FROM payment_attempts WHERE id=$1", id).Scan(&kept); err != nil || !kept {
		t.Fatal("incorrect candidate retirement", kept, err)
	}
	counts().Expect(t, "recovered PayPing", Calls{Start: 1, Verify: 7, Read: 3})
}

// Review exercises the privileged operator procedure, never a public endpoint.
func Review(t *testing.T, db *sql.DB, shop, id, operation string) {
	t.Helper()
	for _, tc := range []struct {
		shop, op string
		want     int64
	}{{"00000000-0000-0000-0000-000000000000", operation, 0}, {shop, "refund:unrelated", 0}, {shop, operation, 1}, {shop, operation, 0}} {
		res, err := db.Exec("UPDATE payment_operation_reviews SET reviewed_at=now() WHERE shop_id=$1 AND attempt_id=$2 AND operation=$3 AND reviewed_at IS NULL", tc.shop, id, tc.op)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := res.RowsAffected(); err != nil || n != tc.want {
			t.Fatal(n, err)
		}
	}
}
