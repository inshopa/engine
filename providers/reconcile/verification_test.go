package reconcile

import (
	"context"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/payping"
	"net/url"
	"testing"
)

type pingProof struct {
	calls, reports int
	report         payping.Report
}

func (p *pingProof) Verify(_ context.Context, token, code string, n, amount int64) (payping.Payment, error) {
	p.calls++
	return payping.Payment{Code: code, ClientRefID: "attempt", Amount: amount/10 + 1, PaymentRefID: n}, nil
}
func (p *pingProof) Report(context.Context, string, string) (payping.Report, error) {
	p.reports++
	return p.report, nil
}

func TestVerificationEvidence(t *testing.T) {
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
		out, err := Payping(t.Context(), &p, "token", "abc", "attempt", 10000, 42)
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
