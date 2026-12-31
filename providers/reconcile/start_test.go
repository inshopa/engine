package reconcile

import (
	"context"
	"errors"
	"fmt"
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
		{bankipg.ErrRejected, payments.Rejected}, {digipay.ErrRejected, payments.Rejected},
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
