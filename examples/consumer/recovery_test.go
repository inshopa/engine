package consumer

import (
	"context"
	"fmt"
	p "inshopa.ir/engine/core/payments"
	"net/http"
	"net/url"
	"testing"

	"inshopa.ir/engine/providers/bankipg"
	r "inshopa.ir/engine/providers/reconcile"
	shared "inshopa.ir/engine/storefront/contracttest"
)

// The example owns only exclusion and persistence. A contender uses a fresh
// connection and the same job ID while the first executor is inside Verify.
func TestOverlappingRecovery(t *testing.T) {
	f := purchase(t, "zibal")
	var clients r.Clients
	g := r.Account{BankCredentials: r.BankCredentials{Merchant: "merchant"}}
	run := func(executor fixture, want bool) {
		executor.db.SetMaxOpenConns(3)
		conn, err := executor.db.Conn(t.Context())
		f.must(err)
		defer conn.Close()
		var held bool
		f.must(conn.QueryRowContext(t.Context(), "SELECT pg_try_advisory_lock(hashtextextended($1,0))", executor.key.AttemptID).Scan(&held))
		if held != want {
			t.Fatal("unexpected claim", held)
		}
		if !held {
			return
		}
		defer func() {
			_, e := conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock(hashtextextended($1,0))", executor.key.AttemptID)
			f.must(e)
		}()
		f.must(executor.run(g, clients, nil))
	}
	shared.ZibalVerification(t, f.db, 10100, func(rt http.RoundTripper) {
		g.Mode = mustMode(t, f.mode)
		var release func()
		var err error
		clients, release, err = g.Connect(rt)
		f.must(err)
		t.Cleanup(release)
	}, func() map[string]any {
		if f.load().Status == "initiating" {
			run(f, true)
		}
		return map[string]any{"attempt_id": f.key.AttemptID}
	}, func(id string) {
		f.must(f.load().Run("GET", url.Values{"trackId": {"777777"}}, nil, r.CallbackHost{Check: func(r.ReturnEvidence) error { run(f, true); return nil }}))
	}, func(id string, _ bool) { run(restart(t, f.dsn, id), true) }, func(id string) { run(restart(t, f.dsn, id), false) })
}

func TestEarlyReceipts(t *testing.T) {
	f := purchase(t, "behpardakht")
	_, err := f.db.Exec("CREATE TABLE candidates (candidate text PRIMARY KEY,fields text NOT NULL)")
	f.must(err)
	b := &bank{multiple: true}
	g := r.Account{Mode: mustMode(t, f.mode), BankCredentials: r.BankCredentials{Mellat: bankipg.MellatCredential{Terminal: 17, Username: "merchant", Password: "fixture"}}}
	clients, release, err := g.Connect(b)
	f.must(err)
	defer release()
	send := func(form url.Values) int {
		e := f.load().Run("POST", form, form, r.CallbackHost{Persist: func(v r.ReturnEvidence) error {
			_, err := f.db.Exec("INSERT INTO candidates VALUES($1,$2) ON CONFLICT DO NOTHING", v.Candidate, v.Fields.Encode())
			return err
		}, Check: func(r.ReturnEvidence) error { t.Fatal("unexpected immediate execution"); return nil }})
		if e != nil {
			return 400
		}
		return 200
	}
	b.early = func() {
		for _, n := range []int{123454, 123455, 123456, 123456} {
			if send(url.Values{"ResCode": {"0"}, "RefId": {"Token42"}, "SaleOrderId": {fmt.Sprint(f.load().BankOrder)}, "SaleReferenceId": {fmt.Sprint(n)}}) != 200 {
				t.Fatal("early receipt")
			}
		}
	}
	f.must(f.run(g, clients, nil))
	shared.MellatCandidates(t, f.db, f.key.AttemptID, send, func() {
		f = restart(t, f.dsn, f.key.AttemptID)
		rows, e := f.db.Query("SELECT fields FROM candidates ORDER BY candidate")
		f.must(e)
		var candidates []url.Values
		for rows.Next() {
			var raw string
			f.must(rows.Scan(&raw))
			v, e := url.ParseQuery(raw)
			f.must(e)
			candidates = append(candidates, v)
		}
		f.must(rows.Err())
		f.must(rows.Close())
		if len(candidates) != 3 || f.run(g, clients, candidates) == nil {
			t.Fatal("missing interrupted settlement")
		}
	}, func() { f = restart(t, f.dsn, f.key.AttemptID); f.must(f.run(g, clients, nil)) }, func() shared.Calls {
		return shared.Calls{Start: b.starts, Verify: b.checks, Read: b.reads, Settle: b.settles}
	})
	f.assert("verified", b.starts, 1)
}
func mustMode(t *testing.T, name string) p.Mode {
	m, ok := p.BuiltinMode(name)
	if !ok {
		t.Fatal(name)
	}
	return m
}
