package reconcile

import (
	"testing"

	"inshopa.ir/engine/providers/zibal"
)

func TestReferenceAndSettlement(t *testing.T) {
	p := zibal.Payment{OrderID: "a", AmountIRR: 40000, TrackID: 12}
	v := zibal.Evidence{OrderID: p.OrderID, AmountIRR: p.AmountIRR, TrackID: p.TrackID, Result: 100, StatusKnown: true, Status: 2, State: zibal.StatePending}
	if Reference(p, v, true) != Unconfirmed || Reference(p, v, false) != Matched || Zibal(p, v) != "pending" {
		t.Fatal("pending evidence")
	}
	v.Status, v.State = 1, zibal.StateVerified
	if Reference(p, v, true) != Matched || Zibal(p, v) != "success" {
		t.Fatal("verified evidence")
	}
	v.AmountIRR++
	if Reference(p, v, false) != Mismatch || Zibal(p, v) == "success" {
		t.Fatal("unrelated amount")
	}
}

func TestAmountBoundaries(t *testing.T) {
	for _, tc := range []struct {
		provider string
		amount   int64
		want     bool
	}{
		{"payping", 9990, false}, {"payping", 10000, true}, {"payping", 10001, false},
		{"irankish", 999999999999, true}, {"irankish", 1000000000000, false},
		{"zibal", 1000, false}, {"zibal_sandbox", 1001, true},
		{"zarinpal", 999, false}, {"zarinpal_sandbox", 1000, true},
	} {
		if AcceptsAmount(tc.provider, tc.amount) != tc.want {
			t.Errorf("%s %d", tc.provider, tc.amount)
		}
	}
}
