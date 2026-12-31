// Package events defines the portable commerce outbox envelope. Resource IDs
// refer to orders or variants. Host identities and payment data stay private.
package events

import "time"

type Kind string

const (
	Paid      Kind = "order.paid"
	Delivered Kind = "order.delivered"
	Low       Kind = "inventory.low"
)

type Event struct {
	ID       string    `json:"id"`
	Shop     string    `json:"shop"`
	Kind     Kind      `json:"type"`
	Resource string    `json:"resource"`
	Created  time.Time `json:"created"`
}

func Backoff(attempt int) time.Duration { return time.Second << min(max(attempt, 1), 10) }
