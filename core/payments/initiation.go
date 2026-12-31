package payments

import "time"

type StartState uint8

const (
	Unknown StartState = iota
	Started
	Rejected
	NotStarted
)

type StartResult struct {
	State          StartState
	Reference, URL string
	Form           map[string]string
}

// ClaimStatus runs only under the order and attempt locks. Pending for
// Bale hands control to the authenticated bot without an outbound Start.
func ClaimStatus(status, mode, order string, expires, now time.Time, allowed, localMock bool) (next string, send bool) {
	if !CanStart(status, localMock && mode == "mock") {
		return status, false
	}
	if order != "pending" || !expires.After(now) || !allowed {
		return "failed", false
	}
	if mode == "bale" || mode == "bale_test" {
		return "pending", false
	}
	return "unknown", true
}
