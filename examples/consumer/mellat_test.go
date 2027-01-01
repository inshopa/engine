package consumer

import (
	"fmt"
	pg "inshopa.ir/engine/commercepg"
	p "inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	r "inshopa.ir/engine/providers/reconcile"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type bank struct{ starts, checks, settles int }

func (b *bank) RoundTrip(req *http.Request) (*http.Response, error) {
	data, e := io.ReadAll(req.Body)
	if e != nil {
		return nil, e
	}
	method, _, _ := strings.Cut(strings.SplitN(string(data), "<m:", 2)[1], " ")
	method, _, _ = strings.Cut(method, ">")
	v := "0"
	switch method {
	case "bpPayRequest":
		b.starts++
		v = "0,Token42"
	case "bpVerifyRequest":
		b.checks++
	case "bpSettleRequest":
		b.settles++
		if b.settles == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		v = "45"
	default:
		return nil, fmt.Errorf("unexpected operation %s", method)
	}
	body := fmt.Sprintf(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><m:%[1]sResponse xmlns:m="http://interfaces.core.sw.bps.com/"><return>%s</return></m:%[1]sResponse></s:Body></s:Envelope>`, method, v)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestMellat(t *testing.T) {
	f := purchase(t, "behpardakht")
	ctx := t.Context()
	transport := new(bank)
	client := bankipg.Client{Transport: transport}
	g := r.BankCredentials{Mellat: bankipg.MellatCredential{Terminal: 17, Username: "merchant", Password: "fixture"}}
	var candidates []url.Values
	run := func() error {
		return f.run(len(candidates) > 0, func(in r.Start) (p.StartResult, error) { return in.Bank(ctx, client, f.mode, g) }, func(a r.Callback) (string, error) {
			payment, err := r.BankInstruction(a.BankOrder, a.Amount, target)
			if err != nil {
				return "", err
			}
			c := r.BankCheck{Payment: payment, Mode: a.Mode, Reference: a.Reference, Receipt: a.Receipt, Candidates: candidates, Save: func(n int64) error { return pg.New(f.db).SaveMellatReceipt(ctx, shop, a.Attempt, a.Reference, n) }}
			return c.Check(ctx, client, g)
		})
	}
	f.must(run())
	a := f.load()
	form := url.Values{"RefId": {"Token42"}, "SaleOrderId": {fmt.Sprint(a.BankOrder)}, "ResCode": {"0"}, "SaleReferenceId": {"4321"}}
	err := a.Run("POST", form, form, r.CallbackHost{Persist: func(e r.ReturnEvidence) error { candidates = append(candidates, e.Fields); return nil }, Check: func(r.ReturnEvidence) error { return run() }})
	if err == nil || f.load().Receipt != 4321 || transport.settles != 1 {
		t.Fatal("missing verified proof after interruption", err)
	}
	f.assert("pending", transport.starts, 0)
	candidates = nil
	f = restart(t, f.dsn, f.key.AttemptID)
	f.must(run())
	f.must(run())
	f.assert("verified", transport.starts, 1)
	if transport.checks != 1 || transport.settles != 2 {
		t.Fatal(transport)
	}
}
