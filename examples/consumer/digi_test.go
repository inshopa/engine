package consumer

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"inshopa.ir/engine/providers/digipay"
	r "inshopa.ir/engine/providers/reconcile"
	shared "inshopa.ir/engine/storefront/contracttest"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(q *http.Request) (*http.Response, error) { return fn(q) }

func TestTrackingRecovery(t *testing.T) {
	f := purchase(t, "digipay")
	_, err := f.db.Exec("CREATE TABLE tracking(code text PRIMARY KEY,fields text NOT NULL,rejected boolean DEFAULT false)")
	f.must(err)
	aid := f.key.AttemptID
	g := r.Account{Mode: mustMode(t, f.mode), Digi: digipay.Credentials{ClientID: "example", ClientSecret: "private", Username: "test", Password: "test"}}
	var calls shared.Calls
	transport := roundTrip(func(req *http.Request) (*http.Response, error) {
		status, body := 200, ""
		switch req.URL.Path {
		case "/digipay/api/oauth/token":
			body = `{"access_token":"token"}`
		case "/digipay/api/tickets/business":
			calls.Start++
			for _, code := range []string{"111", "222", "222"} {
				v := url.Values{"type": {"13"}, "result": {"SUCCESS"}, "providerId": {aid}, "amount": {"10100"}, "trackingCode": {code}}
				f.must(f.load().Run("POST", v, v, r.CallbackHost{Persist: func(e r.ReturnEvidence) error {
					_, err := f.db.Exec("INSERT INTO tracking(code,fields) VALUES($1,$2) ON CONFLICT DO NOTHING", e.Candidate, e.Fields.Encode())
					return err
				}, Check: func(r.ReturnEvidence) error { return nil }}))
			}
			body = `{"result":{"status":0},"ticket":"v2:example","redirectUrl":"https://www.mydigipay.com/web-pay/tgs/v2:example"}`
		case "/digipay/api/purchases/verify":
			var in map[string]string
			f.must(json.NewDecoder(req.Body).Decode(&in))
			switch in["trackingCode"] {
			case "111":
				calls.Rejected++
				status, body = 400, "{}"
			case "222":
				calls.Verify++
				if calls.Verify == 1 {
					return nil, io.ErrUnexpectedEOF
				}
				body = fmt.Sprintf(`{"result":{"status":0},"providerId":%q,"trackingCode":"222","amount":10100,"paymentGateway":10}`, aid)
			default:
				t.Fatal("wrong tracking code")
			}
		default:
			t.Fatal(req.URL.Path)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	clients, release, err := g.Connect(transport)
	f.must(err)
	defer release()
	f.must(f.run(g, clients, nil))
	shared.VerifySequence(t, f.db, aid, "digipay", func(step string) {
		f = restart(t, f.dsn, aid)
		f.reject = func(code string) error {
			_, err := f.db.Exec("UPDATE tracking SET rejected=true WHERE code=$1", code)
			return err
		}
		rows, err := f.db.Query("SELECT fields FROM tracking WHERE NOT rejected ORDER BY code")
		f.must(err)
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
		err = f.run(g, clients, candidates)
		if (err == nil) != (step == "confirmed") {
			t.Fatal(step, err)
		}
	}, func() shared.Calls { return calls })
	if f.load().Reference != "222" {
		t.Fatal("ticket retained as charge reference")
	}
	f.assert("verified", calls.Start, 1)
}
