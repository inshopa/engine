package consumer

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	pg "inshopa.ir/engine/commercepg"
	r "inshopa.ir/engine/providers/reconcile"
	shared "inshopa.ir/engine/storefront/contracttest"
)

type ping struct {
	shared.Calls
	id string
}

const pingCode = "10304221-27c9-4bf8-a012-909acb3fa00c"

func (c *ping) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string
	switch req.URL.Path {
	case "/v3/pay":
		c.Start++
		body = fmt.Sprintf(`{"paymentCode":%q,"amount":1010}`, pingCode)
	case "/v3/pay/verify":
		c.Verify++
		if c.Verify < 3 {
			return nil, context.DeadlineExceeded
		}
		body = fmt.Sprintf(`{"paymentRefId":456,"code":%q,"clientRefId":%q,"amount":1010}`, pingCode, c.id)
	case "/v3/report/" + pingCode:
		c.Read++
		if c.Read == 1 {
			return nil, context.DeadlineExceeded
		}
		body = fmt.Sprintf(`{"paymentStatus":15,"code":%q,"clientRefId":%q,"amount":9999,"refId":"456"}`, pingCode, c.id)
	default:
		return nil, fmt.Errorf("unexpected operation %s", req.URL.Path)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestPaypingLost(t *testing.T) {
	f := purchase(t, "payping")
	c := &ping{id: f.key.AttemptID}
	g := r.Account{Mode: mustMode(t, f.mode), BankCredentials: r.BankCredentials{Merchant: "test-token"}}
	clients, release, err := g.Connect(c)
	f.must(err)
	defer release()
	run := func() error { return f.run(g, clients, nil) }
	f.must(run())
	shared.LostPayping(t, f.db, c.id, func(first bool) {
		form := url.Values{}
		if first {
			form.Set("paymentCode", pingCode)
			form.Set("paymentRefId", "456")
		}
		a := f.load()
		err := a.Run("POST", form, nil, r.CallbackHost{Persist: func(v r.ReturnEvidence) error {
			_, e := pg.New(f.db).PaypingCandidate(t.Context(), shop, c.id, a.Reference, v.Receipt)
			return e
		}, Check: func(r.ReturnEvidence) error { return run() }})
		if err != nil && !first {
			t.Fatal(err)
		}
	}, func() { f = restart(t, f.dsn, c.id); f.must(run()) }, func() shared.Calls { return c.Calls })
	f.assert("verified", c.Start, 1)
}
