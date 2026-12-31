package payments

import "time"

// An initiation claim is persisted as unknown before the provider call.
// Only the local deterministic mock can safely repeat that call.
func CanStart(status string, localMock bool) bool {
	return status == "initiating" || status == "unknown" && localMock
}

func CanPoll(mode string, reference, receipt bool) bool {
	switch mode {
	case "mock":
		return true
	case "behpardakht":
		return reference && receipt
	case "zibal", "zibal_sandbox", "zarinpal", "zarinpal_sandbox", "snapppay", "snapppay_stage", "parsian", "sadad", "pasargad", "irankish", "torobpay", "payping":
		return reference
	default:
		return false
	}
}

// NextWork separates financial mutations from read-only reconciliation.
// "wait" leaves the job retryable. "stop" waits for a new receipt, callback
// or explicit recovery, without sending an ambiguous mutation again.
func NextWork(kind, status string, canInquire, hasCallback bool) string {
	switch kind {
	case "payment":
		if CanStart(status, false) {
			return "start"
		}
		if status == "pending" && hasCallback {
			return "verify"
		}
		if status != "pending" && status != "unknown" {
			return "stop"
		}
		if canInquire {
			return "inquiry"
		}
		if status == "pending" {
			return "wait"
		}
	case "refund", "cancel":
		if status == "new" {
			return kind
		}
		if status == "unknown" && canInquire {
			return kind + "-inquiry"
		}
	}
	return "stop"
}
func Final(outcome string) bool { return outcome == "success" || outcome == "failed" }

func RetryDelay(attempt int, ceiling time.Duration) time.Duration {
	return min(time.Second<<min(max(attempt, 0), 10), ceiling)
}
