package contracttest

import (
	"context"
	"testing"
	"time"

	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/core/value"
)

type ledger struct {
	payments.Settlement
	recorded                bool
	consumed, paid, unknown int
}

func (*ledger) Now() time.Time { return instant }
func (*ledger) NewID() string  { return "charge" }
func (*ledger) ReadAttemptOrder(context.Context, payments.ReadAttemptOrderInput) (string, error) {
	return "order", nil
}
func (*ledger) LockVerificationOrder(context.Context, payments.LockVerificationOrderInput) (payments.LockVerificationOrderRecord, error) {
	return payments.LockVerificationOrderRecord{Status: "pending", ExpiresAt: instant.Add(time.Second)}, nil
}
func (l *ledger) LockAttemptAmount(context.Context, payments.LockAttemptAmountInput) (payments.LockAttemptAmountRecord, error) {
	v := payments.LockAttemptAmountRecord{ExpectedAmountIrr: 125, Status: "pending"}
	if l.recorded {
		v.Status = "verified"
	}
	return v, nil
}
func (l *ledger) ChargeRecorded(context.Context, payments.ChargeRecordedInput) (bool, error) {
	return l.recorded, nil
}
func (*ledger) PaymentHolds(context.Context, payments.ReservationsHeldInput) (bool, error) {
	return true, nil
}
func (*ledger) MarkVerified(context.Context, payments.MarkVerifiedInput) error { return nil }
func (l *ledger) CreateVerifiedCharge(context.Context, payments.CreateVerifiedChargeInput) error {
	l.recorded = true
	return nil
}
func (l *ledger) ConsumeReservations(context.Context, payments.ConsumeReservationsInput) error {
	l.consumed++
	return nil
}
func (*ledger) AcceptPayment(context.Context, payments.AcceptPaymentInput) error { return nil }
func (l *ledger) Paid(context.Context, string, string, string) error             { l.paid++; return nil }
func (*ledger) Verified(context.Context, string, string, string, int64) error    { return nil }
func (l *ledger) MarkUnknown(context.Context, payments.MarkUnknownInput) error {
	l.unknown++
	return nil
}
func TestSettlement(t *testing.T) {
	l := &ledger{}
	txs := 0
	apply := func(state string) (bool, error) {
		return core.Settle(context.Background(), payments.Evidence{AttemptID: "a", Reference: "reference", Amount: 125, Outcome: state},

			func(_ context.Context, f func(*ledger) error) error { txs++; return f(l) })
	}
	for _, state := range []string{"unknown", "pending"} {
		if done, e := apply(state); done || e != nil {
			t.Fatal(done, e)
		}
	}
	if txs != 1 || l.unknown != 1 {
		t.Fatal("uncertain payment did not use the settlement lock")
	}
	for range 2 {
		if done, e := apply("success"); !done || e != nil {
			t.Fatal(done, e)
		}
	}
	if l.paid != 1 || l.consumed != 1 {
		t.Fatal("duplicate settlement")
	}
}

type refund struct {
	payments.UpdateStore
	outcome payments.OutcomeReplayRecord
	stock   int64
}

func (*refund) OrderID(context.Context, payments.OrderIDInput) (string, error) { return "o", nil }
func (*refund) AcceptedAttemptLock(context.Context, payments.AcceptedAttemptLockInput) (value.String, error) {
	return value.String{Valid: true, String: "a"}, nil
}
func (*refund) RequestLock(context.Context, payments.RequestLockInput) (payments.RequestLockRecord, error) {
	return payments.RequestLockRecord{PaymentAttemptID: "a", Status: "approved", RequestedAmountIrr: 125, ApprovedAmountIrr: 125}, nil
}
func (s *refund) OutcomeReplay(context.Context, payments.OutcomeReplayInput) (payments.OutcomeReplayRecord, error) {
	if s.outcome.ID == "" {
		return s.outcome, value.Missing
	}
	return s.outcome, nil
}
func (*refund) OutcomeChargeLock(context.Context, payments.OutcomeChargeLockInput) (payments.OutcomeChargeLockRecord, error) {
	return payments.OutcomeChargeLockRecord{AmountIrr: 125, Disposition: "accepted"}, nil
}
func (*refund) ReturnedTotal(context.Context, payments.ReturnedTotalInput) (string, error) {
	return "0", nil
}
func (*refund) ReferenceExists(context.Context, payments.ReferenceExistsInput) (bool, error) {
	return false, nil
}
func (s *refund) CreateOutcome(_ context.Context, in payments.CreateOutcomeInput) (int64, error) {
	s.outcome = payments.OutcomeReplayRecord{ID: in.ID, RequestHash: in.Hash}
	return 1, nil
}
func (*refund) ItemLock(context.Context, payments.ItemLockInput) (payments.ItemLockRecord, error) {
	return payments.ItemLockRecord{Quantity: 1, VariantID: "v"}, nil
}
func (*refund) ConsumedQuantity(context.Context, payments.ConsumedQuantityInput) (string, error) {
	return "1", nil
}
func (*refund) IncrementItemRestocked(context.Context, payments.IncrementItemRestockedInput) error {
	return nil
}
func (s *refund) RestockVariant(_ context.Context, in payments.RestockVariantInput) (int64, error) {
	s.stock += in.Quantity
	return 1, nil
}
func (*refund) Changed(context.Context, string) error { return nil }
func (*refund) CreateStockAdjustment(context.Context, payments.CreateStockAdjustmentInput) error {
	return nil
}
func (*refund) UpdateRequest(context.Context, payments.UpdateRequestInput) error { return nil }
func (*refund) RefreshShipmentHold(context.Context, payments.RefreshShipmentHoldInput) error {
	return nil
}
func (*refund) RespondWorkflow(context.Context, payments.RespondWorkflowInput) error { return nil }
func (*refund) NewID() string                                                        { return "adjustment" }
func (*refund) Audit(context.Context, string, string, any) error                     { return nil }
func TestRefundLimitsAndReplay(t *testing.T) {
	s := &refund{}
	in := payments.Update{Action: "record_return", Response: "refunded", ReturnedAmount: 126, ExternalNamespace: "manual", ExternalReference: "record", Restock: []payments.Restock{{OrderItemID: "11111111-1111-1111-1111-111111111111", Quantity: 1}}}
	apply := func() (payments.RefundResult, error) {
		return payments.UpdateRefund(context.Background(), s, "seller", "s", "r", "key", "hash", "outcome", in)
	}
	if _, e := apply(); e != fault.ReturnExceedsApproval || s.stock != 0 {
		t.Fatal(e)
	}
	in.ReturnedAmount = 125
	for i := range 2 {
		r, e := apply()
		if e != nil || r.ID != "outcome" || r.Replayed != (i == 1) || s.stock != 1 {
			t.Fatal(r, e, s.stock)
		}
	}
}
