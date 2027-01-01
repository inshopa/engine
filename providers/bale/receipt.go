// Package bale validates receipts from an authenticated seller bot.
package bale

import (
	"crypto/subtle"
	"errors"
	"inshopa.ir/engine/core/payments"
	"strings"
	"time"
)

type Invoice struct {
	Attempt, Status, Payload string
	Amount                   int64
}

func (i Invoice) Open(order string, expires, now time.Time) bool {
	return i.Status == "pending" && order == "pending" && now.Before(expires) && i.Amount > 0
}

var ErrReceipt = errors.New("invalid invoice receipt")
var ErrClosed = errors.New("invoice attempt closed")

// The host authenticates the bot first. Core.Settle checks receipt replay and
// the database enforces unique references across orders inside that transaction.
func (i Invoice) Record(payload, currency, ref string, amount int64, settle func(payments.Evidence) (bool, error)) (bool, error) {
	if i.Payload == "" || subtle.ConstantTimeCompare([]byte(payload), []byte(i.Payload)) != 1 || i.Amount <= 0 || !ValidReceipt(amount, i.Amount, currency, ref) {
		return false, ErrReceipt
	}
	if i.Status != "pending" && i.Status != "verified" {
		return false, ErrClosed
	}
	return settle(payments.Evidence{AttemptID: i.Attempt, Outcome: "success", Reference: "bale:" + ref, Amount: i.Amount})
}

func ValidReceipt(amount, expected int64, currency, ref string) bool {
	return amount == expected && currency == "IRR" && len(ref) > 0 && len(ref) <= 200 && ref == strings.TrimSpace(ref) && !strings.ContainsAny(ref, "\r\n\x00")
}
