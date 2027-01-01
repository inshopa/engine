package payments

import (
	"errors"
	"time"
)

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

// PaymentWork binds a persisted attempt to the worker that owns it. Cloud
// queues initiation and reconciliation separately. Standalone runs both.
// Claim must atomically recheck eligibility and persist unknown before I/O.
type PaymentWork struct {
	Status                                  string
	CanInquire, HasCallback, BoundReference bool
	ReplayLocalMock, VerifyWithoutReference bool
	Claim                                   func() (bool, error)
	Start                                   func() (bool, error)
	Reconcile                               func(operation string) (bool, error)
}

// CanRecheck allows a late inquiry against saved evidence only. A callback
// cannot supply a new reference or restart a rejected attempt.
func (w PaymentWork) CanRecheck() bool {
	return w.Status == "failed" && w.BoundReference && w.CanInquire
}

// RunPayment returns whether this worker has finished its part. An unknown
// real initiation is never reissued, even if a callback or job repeats.
func RunPayment(w PaymentWork) (bool, error) {
	status := w.Status
	if status == "unknown" && w.ReplayLocalMock && w.Start != nil {
		status = "initiating"
	}
	op := NextWork("payment", status, w.CanInquire, w.HasCallback)
	if status == "unknown" && w.HasCallback && w.VerifyWithoutReference {
		op = "verify"
	}
	if w.CanRecheck() {
		op = "inquiry"
	}
	switch op {
	case "start":
		if w.Start == nil {
			return false, nil
		} // separate reconciliation job
		claimed, err := w.Claim()
		if err != nil || !claimed {
			return err == nil, err
		}
		return w.Start()
	case "stop":
		// Cloud keeps an unresolved reference eligible for later recovery.
		// Standalone will enqueue fresh work on receipt of a callback.
		return status != "unknown" || w.Start != nil, nil
	default:
		if w.Reconcile == nil {
			return true, nil
		} // separate initiation job
		if op == "wait" {
			return false, nil
		}
		return w.Reconcile(op)
	}
}

// InstallmentStep uses the provider's current state, not the last response
// seen by a worker. A failed local attempt may only observe a late settlement.
func InstallmentStep(remote string, allowVerify, inquiryOnly bool) string {
	switch remote {
	case "SETTLE":
		return "success"
	case "REVERT":
		return "failed"
	case "VERIFY":
		if !inquiryOnly {
			return "settle"
		}
	case "PENDING":
		if allowVerify && !inquiryOnly {
			return "verify"
		}
	default:
		return "invalid"
	}
	return "wait"
}

// Verification only persists definitive results and explicit ambiguity.
// Waiting and transport failures leave existing evidence untouched.
func Verification(outcome string, err error, apply func(string) (bool, error)) (bool, error) {
	if err != nil {
		return false, err
	}
	switch outcome {
	case "success", "failed", "unknown":
		return apply(outcome)
	case "", "pending":
		return false, nil
	default:
		return false, errors.New("invalid verification outcome")
	}
}

// Cycle runs one unit of built-in payment work. Claim and Save use separate
// committed transactions. Submit and Check never run inside either transaction.
// Hosts with separate queues omit the phase owned by the other queue.
type Cycle struct {
	Claim  func() (bool, error)
	Submit func() (StartResult, error)
	Save   func(StartResult) error
	Check  func(string) (Evidence, error)
	Apply  func(Evidence) (bool, error)
}

func (w PaymentWork) Execute(c Cycle) (bool, error) {
	w.Claim = c.Claim
	if c.Submit != nil {
		if c.Claim == nil || c.Save == nil {
			return false, errors.New("incomplete payment initiation")
		}
		w.Start = func() (bool, error) {
			v, err := c.Submit()
			if err != nil || v.State == Unknown {
				return false, err
			}
			if err = c.Save(v); err != nil {
				return false, err
			}
			return v.State != Started, nil
		}
	}
	if c.Check != nil {
		if c.Apply == nil {
			return false, errors.New("missing payment settlement")
		}
		w.Reconcile = func(op string) (bool, error) {
			evidence, err := c.Check(op)
			return Verification(evidence.Outcome, err, func(string) (bool, error) { return c.Apply(evidence) })
		}
	}
	return RunPayment(w)
}
