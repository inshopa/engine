package contracttest

import (
	"testing"
	"time"

	"inshopa.ir/engine/core/payments"
)

func TestClaimStatus(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		state, mode, order      string
		expired, denied, replay bool
		next                    string
		send                    bool
	}{
		{"initiating", "zibal", "pending", false, false, false, "unknown", true},
		{"initiating", "zibal", "pending", true, false, false, "failed", false},
		{"initiating", "zibal", "cancelled", false, false, false, "failed", false},
		{"initiating", "zibal", "expired", false, false, false, "failed", false},
		{"initiating", "zibal", "pending", false, true, false, "failed", false},
		{"initiating", "bale", "pending", false, false, false, "pending", false},
		{"unknown", "zibal", "pending", false, false, true, "unknown", false},
		{"unknown", "mock", "pending", false, false, true, "unknown", true},
		{"unknown", "mock", "pending", false, false, false, "unknown", false},
		{"verified", "mock", "pending", false, false, true, "verified", false},
	} {
		expires := now.Add(time.Minute)
		if tc.expired {
			expires = now
		}
		got, send := payments.ClaimStatus(tc.state, tc.mode, tc.order, expires, now, !tc.denied, tc.replay)
		if got != tc.next || send != tc.send {
			t.Errorf("%+v => %s, %v", tc, got, send)
		}
	}
}
