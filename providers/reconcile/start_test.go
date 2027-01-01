package reconcile

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/digipay"
	"inshopa.ir/engine/providers/snapppay"
	"inshopa.ir/engine/providers/torobpay"
	"inshopa.ir/engine/providers/zarinpal"
	"inshopa.ir/engine/providers/zibal"
)

func TestStartOutcome(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want payments.StartState
	}{
		{bankipg.ErrNotStarted, payments.NotStarted}, {errors.Join(torobpay.ErrNotStarted, torobpay.ErrRejected), payments.NotStarted}, {bankipg.ErrRejected, payments.Rejected}, {digipay.ErrRejected, payments.Rejected},
		{snapppay.ErrRejected, payments.Rejected}, {torobpay.ErrRejected, payments.Rejected},
		{snapppay.ErrNotStarted, payments.NotStarted}, {torobpay.ErrNotStarted, payments.NotStarted},
		{digipay.ErrLogin, payments.NotStarted}, {zarinpal.ErrInput, payments.NotStarted}, {zibal.ErrInput, payments.NotStarted},
		{context.DeadlineExceeded, payments.Unknown},
	} {
		out, err := startResult("", "", fmt.Errorf("provider: %w", tc.err))
		if out.State != tc.want || (tc.want == payments.Unknown) != errors.Is(err, tc.err) {
			t.Fatalf("%v => %+v %v", tc.err, out, err)
		}
	}
}

func TestRedirect(t *testing.T) {
	for _, tc := range []struct{ mode, prefix, host string }{{"zarinpal", "A", "payment.zarinpal.com"}, {"zarinpal_sandbox", "S", "sandbox.zarinpal.com"}} {
		for _, prefix := range []string{"A", "S"} {
			authority := prefix + strings.Repeat("0", 35)
			dest, _ := Redirect(tc.mode, authority, "", bankipg.DorsaCredential{})
			want := ""
			if prefix == tc.prefix {
				want = "https://" + tc.host + "/pg/StartPay/" + authority
			}
			if dest != want {
				t.Fatal(tc.mode, prefix, dest)
			}
		}
	}
	for _, mode := range []string{"zibal", "zibal_sandbox", "zarinpal", "payping", "parsian", "sadad", "irankish", "behpardakht", "pasargad", "snapppay", "torobpay", "digipay"} {
		if dest, form := Redirect(mode, "", "https://wrong.example/test", bankipg.DorsaCredential{}); dest != "" || form != nil {
			t.Fatal(mode, dest)
		}
	}
	if dest, form := Redirect("behpardakht", "abc123", "", bankipg.DorsaCredential{}); dest != bankipg.MellatStartURL || form["RefId"] != "abc123" {
		t.Fatal(dest, form)
	}
}

type unexpectedPurchase struct{ calls int }

func (c *unexpectedPurchase) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls++
	return nil, context.DeadlineExceeded
}

func TestBankPreparation(t *testing.T) {
	start := Start{BankOrder: 123, Amount: 110000, Callback: "https://shop.example/return"}
	for _, provider := range []string{"sadad", "irankish"} {
		t.Run(provider, func(t *testing.T) {
			transport := new(unexpectedPurchase)
			// Valid order, invalid local credentials. No request can have left the host.
			result, err := start.Bank(t.Context(), bankipg.Client{Transport: transport}, provider, BankCredentials{})
			if err != nil || result.State != payments.NotStarted || transport.calls != 0 {
				t.Fatalf("state=%v calls=%d error=%v", result.State, transport.calls, err)
			}
		})
	}
}
