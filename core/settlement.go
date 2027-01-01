package core

import (
	"context"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/core/value"
)

// Settle receives verified provider evidence. Pending and unknown callbacks
// cannot initiate a payment or consume reservations.
func Settle[T payments.Settlement](ctx context.Context, in payments.Evidence, within Within[T]) (bool, error) {
	switch in.Outcome {
	case "pending":
		return false, nil
	case "unknown", "success", "failed":
	default:
		return false, fault.Conflict
	}
	return Run(ctx, within, func(ctx context.Context, s T) (bool, error) { return settle(ctx, s, in) })
}

// Keep the lock order shared by all gateways. Record the charge before
// consuming the reservation and publishing any transactional effects.
func settle(ctx context.Context, s payments.Settlement, in payments.Evidence) (bool, error) {
	aid := in.AttemptID
	orderID, err := s.ReadAttemptOrder(ctx, payments.ReadAttemptOrderInput{AttemptID: aid})
	if err != nil {
		return false, err
	}
	order, err := s.LockVerificationOrder(ctx, payments.LockVerificationOrderInput{OrderID: orderID, ShopID: in.ShopID})
	if err != nil {
		return false, err
	}
	attempt, err := s.LockAttemptAmount(ctx, payments.LockAttemptAmountInput{AttemptID: aid})
	if err != nil {
		return false, err
	}
	if (in.OrderID != "" && orderID != in.OrderID) || (in.ShopID != "" && order.ShopID != in.ShopID) {
		return false, fault.Conflict
	}
	if in.Reference == "" && in.Outcome != "unknown" {
		return false, fault.Conflict
	}
	// The purchase ticket and the final DigiPay tracking code are distinct.
	// Bale supplies its receipt only after an authenticated bot submission.
	if attempt.ProviderReference.Valid && attempt.ProviderReference.String != in.Reference &&
		!(attempt.Status != "verified" && in.Outcome == "success" && (attempt.Provider == "digipay" || attempt.Provider == "bale")) {
		return false, fault.Conflict
	}
	if in.Outcome == "unknown" || in.Amount != attempt.ExpectedAmountIrr {
		if attempt.Status != "pending" {
			return false, nil
		}
		return false, s.MarkUnknown(ctx, payments.MarkUnknownInput{AttemptID: aid})
	}
	if attempt.Status == "verified" {
		recorded, err := s.ChargeRecorded(ctx, payments.ChargeRecordedInput{AttemptID: aid})
		if err != nil || recorded || in.Outcome != "success" {
			return recorded, err
		}
	}
	ref := value.String{String: in.Reference, Valid: true}
	if in.Outcome == "failed" {
		err = s.MarkFailedReference(ctx, payments.MarkFailedReferenceInput{Reference: ref, AttemptID: aid})
		return err == nil, err
	}
	disposition, err := payments.Disposition(ctx, s, orderID, aid, order)
	if err != nil {
		return false, err
	}
	if err = s.MarkVerified(ctx, payments.MarkVerifiedInput{Reference: ref, AttemptID: aid}); err != nil {
		return false, err
	}
	if err = s.CreateVerifiedCharge(ctx, payments.CreateVerifiedChargeInput{ChargeID: s.NewID(), AttemptID: aid, AmountIrr: in.Amount, Disposition: disposition}); err != nil {
		return false, err
	}
	if disposition == "accepted" {
		if err = s.ConsumeReservations(ctx, payments.ConsumeReservationsInput{OrderID: orderID}); err != nil {
			return false, err
		}
		if err = s.AcceptPayment(ctx, payments.AcceptPaymentInput{AttemptID: value.String{String: aid, Valid: true}, OrderID: orderID}); err != nil {
			return false, err
		}
		if err = s.Paid(ctx, order.ShopID, orderID, aid); err != nil {
			return false, err
		}
	} else {
		if disposition == "stock_unavailable" {
			if err = s.MarkResolution(ctx, payments.MarkResolutionInput{OrderID: orderID}); err != nil {
				return false, err
			}
		}
		if err = s.Resolution(ctx, aid, disposition); err != nil {
			return false, err
		}
	}
	err = s.Verified(ctx, aid, orderID, disposition, in.Amount)
	return err == nil, err
}
