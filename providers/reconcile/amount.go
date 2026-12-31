package reconcile

import (
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/payping"
	"inshopa.ir/engine/providers/zarinpal"
	"inshopa.ir/engine/providers/zibal"
)

// AcceptsAmount applies the same IRR limits as the built-in provider clients.
// Custom handlers and mock providers own their own admission rules.
func AcceptsAmount(mode string, amount int64) bool {
	switch mode {
	case "irankish":
		return amount > 0 && amount <= bankipg.IranKishMaxAmountIRR
	case "payping":
		return payping.ValidAmountIRR(amount)
	case "zarinpal", "zarinpal_sandbox":
		return amount >= zarinpal.MinimumAmountIRR
	case "zibal", "zibal_sandbox":
		return amount >= zibal.MinimumAmountIRR
	}
	return true
}
