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
