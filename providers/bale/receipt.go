// Package bale validates receipts from an authenticated seller bot.
package bale

import "strings"

func ValidReceipt(amount, expected int64, currency, ref string) bool {
	return amount == expected && currency == "IRR" && len(ref) > 0 && len(ref) <= 200 && ref == strings.TrimSpace(ref) && !strings.ContainsAny(ref, "\r\n\x00")
}
