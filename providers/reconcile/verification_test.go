package reconcile

import (
	"context"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/payping"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type pingProof struct {
	calls, reports int
	valid          int64
	report         payping.Report
}

func (p *pingProof) Verify(_ context.Context, token, code string, n, amount int64) (payping.Payment, error) {
	p.calls++
	if p.valid == n {
		return payping.Payment{Code: code, ClientRefID: "attempt", Amount: amount / 10, PaymentRefID: n}, nil
	}
	return payping.Payment{Code: code, ClientRefID: "attempt", Amount: amount/10 + 1, PaymentRefID: n}, nil
}
func (p *pingProof) Report(context.Context, string, string) (payping.Report, error) {
	p.reports++
	return p.report, nil
}

func TestVerificationEvidence(t *testing.T) {
	for _, ids := range [][]int64{{789, 456}, {456, 789}} {
		probe := pingProof{valid: 456}
		var removed []int64
		result, err := Payping(t.Context(), &probe, "token", "abc", "attempt", 10000, ids, func(id int64) error { removed = append(removed, id); return nil })
		if err != nil || result != "success" || probe.reports != 0 || probe.calls != len(removed)+1 || (ids[0] == 789 && (len(removed) != 1 || removed[0] != 789)) || (ids[0] == 456 && len(removed) != 0) {
			t.Fatal(result, err, probe, removed)
		}
	}

	for _, form := range []url.Values{{"paymentCode": {"abc"}, "paymentRefId": {"42"}}, {"data": {`{"paymentCode":"abc","paymentRefId":42}`}, "status": {"1"}}} {
		n, err := PaypingReceipt(form, form, "abc")
		if err != nil || n != 42 {
			t.Fatal(n, err)
		}
		if _, err := PaypingReceipt(form, form, "other"); err == nil {
			t.Fatal("unbound code")
		}
	}
	if Authority(url.Values{"Authority": {"wrong"}}, "original") == nil {
		t.Fatal("unbound authority")
	}
	status := 5
	p := pingProof{report: payping.Report{Payment: payping.Payment{Code: "abc", Amount: 10000, ClientRefID: "attempt"}, Status: &status, RefID: "42"}}
	for _, want := range []string{"pending", "success", "pending"} {
		out, err := Payping(t.Context(), &p, "token", "abc", "attempt", 10000, []int64{42}, nil)
		if err != nil || out != want || p.calls != 1 || p.reports != 1 {
			t.Fatal(out, err, p)
		}
		p.calls, p.reports = 0, 0
		if status == 15 {
			p.report.Amount = 1000
		}
		status = 15
	}
	for _, value := range []string{"success", "failed", "pending", "unknown", ""} {
		for _, e := range []error{nil, context.DeadlineExceeded} {
			applied := false
			_, err := payments.Verification(value, e, func(v string) (bool, error) { applied = v == value; return true, nil })
			if err != e || applied != (e == nil && value != "pending" && value != "") {
				t.Fatal(value, e, applied)
			}
		}
	}
}

type receiptTransport func(*http.Request) (*http.Response, error)

func (f receiptTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestMellatCandidateRecovery(t *testing.T) {
	var saved int64
	var rejected []string
	b := BankCheck{Mode: "behpardakht", Reference: "MellatToken", Payment: bankipg.Payment{OrderID: 12, Amount: 10100},
		Save: func(n int64) error {
			if saved != 0 {
				t.Fatal("duplicate save")
			}
			saved = n
			return nil
		},
		Reject: func(key string) error { rejected = append(rejected, key); return nil }}
	for _, n := range []string{"10", "11", "12"} {
		b.Candidates = append(b.Candidates, url.Values{"RefId": {b.Reference}, "ResCode": {"0"}, "SaleOrderId": {"12"}, "SaleReferenceId": {n}})
	}
	steps := []struct{ method, receipt, result string }{
		{"bpVerifyRequest", "10", ""}, {"bpInquiryRequest", "10", ""},
		{"bpVerifyRequest", "11", "42"}, {"bpVerifyRequest", "12", "0"},
		{"bpSettleRequest", "12", ""}, {"bpSettleRequest", "12", "45"},
	}
	calls := 0
	client := bankipg.Client{Transport: receiptTransport(func(req *http.Request) (*http.Response, error) {
		if calls >= len(steps) {
			t.Fatal("extra request")
		}
		step := steps[calls]
		calls++
		body, err := io.ReadAll(req.Body)
		if err != nil || !strings.Contains(string(body), "<m:"+step.method) || !strings.Contains(string(body), "<saleReferenceId>"+step.receipt+"</saleReferenceId>") {
			t.Fatalf("wrong operation at call %d", calls)
		}
		if step.method == "bpSettleRequest" && saved != 12 {
			t.Fatal("settle before save")
		}
		if step.result == "" {
			return nil, io.ErrUnexpectedEOF
		}
		tag := step.method + "Response"
		xml := `<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><m:` + tag + ` xmlns:m="http://interfaces.core.sw.bps.com/"><return>` + step.result + `</return></m:` + tag + `></soap:Body></soap:Envelope>`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(xml))}, nil
	})}
	cred := BankCredentials{Mellat: bankipg.MellatCredential{Terminal: 17, Username: "test", Password: "test"}}
	if _, err := b.Check(t.Context(), client, cred); err == nil || calls != 5 || saved != 12 || len(rejected) != 1 || rejected[0] != "MellatToken:11" {
		t.Fatal(err, calls, saved, rejected)
	}
	b.Receipt = saved
	if state, err := b.Check(t.Context(), client, cred); err != nil || state != "success" || calls != 6 {
		t.Fatal(state, err, calls)
	}
}
