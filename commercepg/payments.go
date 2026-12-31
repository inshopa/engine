package commercepg

import (
	"context"
	"database/sql"
	"time"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/core/value"
)

func (s Store) AcceptPayment(ctx context.Context, in payments.AcceptPaymentInput) error {
	return s.q.CommerceAcceptPayment(ctx, dbquery.CommerceAcceptPaymentParams{
		AttemptID: sql.NullString(in.AttemptID),
		OrderID:   in.OrderID,
	})
}

func (s Store) ConsumeReservations(ctx context.Context, in payments.ConsumeReservationsInput) error {
	return s.q.CommerceConsumeReservations(ctx, dbquery.CommerceConsumeReservationsParams(in))
}

func (s Store) ExpireOrder(ctx context.Context, in payments.ExpireOrderInput) error {
	return s.q.CommerceExpireOrder(ctx, dbquery.CommerceExpireOrderParams(in))
}

func (s Store) MarkResolution(ctx context.Context, in payments.MarkResolutionInput) error {
	return s.q.CommerceMarkResolution(ctx, dbquery.CommerceMarkResolutionParams(in))
}

func (s Store) PaymentHolds(ctx context.Context, in payments.ReservationsHeldInput) (bool, error) {
	v, err := s.q.CommerceReservationsHeld(ctx, dbquery.CommerceReservationsHeldParams(in))
	return v, Missing(err)
}

func (s Store) ChargeRecorded(ctx context.Context, in payments.ChargeRecordedInput) (bool, error) {
	v, err := s.q.PaymentChargeRecorded(ctx, dbquery.PaymentChargeRecordedParams(in))
	return v, Missing(err)
}

func (s Store) CreateVerifiedCharge(ctx context.Context, in payments.CreateVerifiedChargeInput) error {
	return s.q.PaymentCreateVerifiedCharge(ctx, dbquery.PaymentCreateVerifiedChargeParams(in))
}

func (s Store) LockAttemptAmount(ctx context.Context, in payments.LockAttemptAmountInput) (payments.LockAttemptAmountRecord, error) {
	v, err := s.q.PaymentLockAttemptAmount(ctx, dbquery.PaymentLockAttemptAmountParams(in))
	return payments.LockAttemptAmountRecord{
		Status:            v.Status,
		ExpectedAmountIrr: v.ExpectedAmountIrr,
		ProviderReference: value.String(v.ProviderReference),
		Provider:          v.Provider,
	}, Missing(err)
}

func (s Store) MarkFailedReference(ctx context.Context, in payments.MarkFailedReferenceInput) error {
	return s.q.PaymentMarkFailedReference(ctx, dbquery.PaymentMarkFailedReferenceParams{
		Reference: sql.NullString(in.Reference),
		AttemptID: in.AttemptID,
	})
}

func (s Store) MarkUnknown(ctx context.Context, in payments.MarkUnknownInput) error {
	return s.q.PaymentMarkUnknown(ctx, dbquery.PaymentMarkUnknownParams(in))
}

func (s Store) MarkVerified(ctx context.Context, in payments.MarkVerifiedInput) error {
	return s.q.PaymentMarkVerified(ctx, dbquery.PaymentMarkVerifiedParams{
		Reference: sql.NullString(in.Reference),
		AttemptID: in.AttemptID,
	})
}

func (s Store) ReadAttemptOrder(ctx context.Context, in payments.ReadAttemptOrderInput) (string, error) {
	v, err := s.q.PaymentReadAttemptOrder(ctx, dbquery.PaymentReadAttemptOrderParams(in))
	return v, Missing(err)
}

func (s Store) AcceptedAttemptLock(ctx context.Context, in payments.AcceptedAttemptLockInput) (value.String, error) {
	v, err := s.q.RefundAcceptedAttemptLock(ctx, dbquery.RefundAcceptedAttemptLockParams(in))
	return value.String(v), Missing(err)
}

func (s Store) ActiveRequest(ctx context.Context, in payments.ActiveRequestInput) (bool, error) {
	v, err := s.q.RefundActiveRequest(ctx, dbquery.RefundActiveRequestParams(in))
	return v, Missing(err)
}

func (s Store) ConsumedQuantity(ctx context.Context, in payments.ConsumedQuantityInput) (string, error) {
	v, err := s.q.RefundConsumedQuantity(ctx, dbquery.RefundConsumedQuantityParams(in))
	return v, Missing(err)
}

func (s Store) CreateOutcome(ctx context.Context, in payments.CreateOutcomeInput) (int64, error) {
	v, err := s.q.RefundCreateOutcome(ctx, dbquery.RefundCreateOutcomeParams(in))
	return v, Missing(err)
}

func (s Store) CreateRequest(ctx context.Context, in payments.CreateRequestInput) error {
	return s.q.RefundCreateRequest(ctx, dbquery.RefundCreateRequestParams(in))
}

func (s Store) CreateStockAdjustment(ctx context.Context, in payments.CreateStockAdjustmentInput) error {
	return s.q.RefundCreateStockAdjustment(ctx, dbquery.RefundCreateStockAdjustmentParams(in))
}

func (s Store) CreateWorkflow(ctx context.Context, in payments.CreateWorkflowInput) (time.Time, error) {
	v, err := s.q.RefundCreateWorkflow(ctx, dbquery.RefundCreateWorkflowParams(in))
	return v, Missing(err)
}

func (s Store) HoldShipment(ctx context.Context, in payments.HoldShipmentInput) error {
	return s.q.RefundHoldShipment(ctx, dbquery.RefundHoldShipmentParams(in))
}

func (s Store) IncrementItemRestocked(ctx context.Context, in payments.IncrementItemRestockedInput) error {
	return s.q.RefundIncrementItemRestocked(ctx, dbquery.RefundIncrementItemRestockedParams(in))
}

func (s Store) ItemLock(ctx context.Context, in payments.ItemLockInput) (payments.ItemLockRecord, error) {
	v, err := s.q.RefundItemLock(ctx, dbquery.RefundItemLockParams(in))
	return payments.ItemLockRecord(v), Missing(err)
}

func (s Store) OrderID(ctx context.Context, in payments.OrderIDInput) (string, error) {
	v, err := s.q.RefundOrderID(ctx, dbquery.RefundOrderIDParams(in))
	return v, Missing(err)
}

func (s Store) OutcomeChargeLock(ctx context.Context, in payments.OutcomeChargeLockInput) (payments.OutcomeChargeLockRecord, error) {
	v, err := s.q.RefundOutcomeChargeLock(ctx, dbquery.RefundOutcomeChargeLockParams(in))
	return payments.OutcomeChargeLockRecord(v), Missing(err)
}

func (s Store) OutcomeReplay(ctx context.Context, in payments.OutcomeReplayInput) (payments.OutcomeReplayRecord, error) {
	v, err := s.q.RefundOutcomeReplay(ctx, dbquery.RefundOutcomeReplayParams(in))
	return payments.OutcomeReplayRecord(v), Missing(err)
}

func (s Store) ReferenceExists(ctx context.Context, in payments.ReferenceExistsInput) (bool, error) {
	v, err := s.q.RefundReferenceExists(ctx, dbquery.RefundReferenceExistsParams(in))
	return v, Missing(err)
}

func (s Store) RefreshShipmentHold(ctx context.Context, in payments.RefreshShipmentHoldInput) error {
	return s.q.RefundRefreshShipmentHold(ctx, dbquery.RefundRefreshShipmentHoldParams(in))
}

func (s Store) RequestChargeLock(ctx context.Context, in payments.RequestChargeLockInput) (int64, error) {
	v, err := s.q.RefundRequestChargeLock(ctx, dbquery.RefundRequestChargeLockParams(in))
	return v, Missing(err)
}

func (s Store) RequestLock(ctx context.Context, in payments.RequestLockInput) (payments.RequestLockRecord, error) {
	v, err := s.q.RefundRequestLock(ctx, dbquery.RefundRequestLockParams(in))
	return payments.RequestLockRecord(v), Missing(err)
}

func (s Store) RequestOrderLock(ctx context.Context, in payments.RequestOrderLockInput) (payments.RequestOrderLockRecord, error) {
	v, err := s.q.RefundRequestOrderLock(ctx, dbquery.RefundRequestOrderLockParams(in))
	return payments.RequestOrderLockRecord{
		ShopID:                   v.ShopID,
		AcceptedPaymentAttemptID: value.String(v.AcceptedPaymentAttemptID),
		FulfillmentStatus:        v.FulfillmentStatus,
	}, Missing(err)
}

func (s Store) RequestReplay(ctx context.Context, in payments.RequestReplayInput) (payments.RequestReplayRecord, error) {
	v, err := s.q.RefundRequestReplay(ctx, dbquery.RefundRequestReplayParams(in))
	return payments.RequestReplayRecord(v), Missing(err)
}

func (s Store) ResolveWorkflow(ctx context.Context, in payments.ResolveWorkflowInput) error {
	return s.q.RefundResolveWorkflow(ctx, dbquery.RefundResolveWorkflowParams(in))
}

func (s Store) RespondWorkflow(ctx context.Context, in payments.RespondWorkflowInput) error {
	return s.q.RefundRespondWorkflow(ctx, dbquery.RefundRespondWorkflowParams(in))
}

func (s Store) RestockVariant(ctx context.Context, in payments.RestockVariantInput) (int64, error) {
	v, err := s.q.RefundRestockVariant(ctx, dbquery.RefundRestockVariantParams(in))
	return v, Missing(err)
}

func (s Store) ReturnedTotal(ctx context.Context, in payments.ReturnedTotalInput) (string, error) {
	v, err := s.q.RefundReturnedTotal(ctx, dbquery.RefundReturnedTotalParams(in))
	return v, Missing(err)
}

func (s Store) UpdateRequest(ctx context.Context, in payments.UpdateRequestInput) error {
	return s.q.RefundUpdateRequest(ctx, dbquery.RefundUpdateRequestParams(in))
}

func (s Store) WithdrawOrderLock(ctx context.Context, in payments.WithdrawOrderLockInput) (string, error) {
	v, err := s.q.RefundWithdrawOrderLock(ctx, dbquery.RefundWithdrawOrderLockParams(in))
	return v, Missing(err)
}

func (s Store) WithdrawRequest(ctx context.Context, in payments.WithdrawRequestInput) error {
	return s.q.RefundWithdrawRequest(ctx, dbquery.RefundWithdrawRequestParams(in))
}

func (s Store) WithdrawRequestLock(ctx context.Context, in payments.WithdrawRequestLockInput) (payments.WithdrawRequestLockRecord, error) {
	v, err := s.q.RefundWithdrawRequestLock(ctx, dbquery.RefundWithdrawRequestLockParams(in))
	return payments.WithdrawRequestLockRecord(v), Missing(err)
}

type CheckoutResult dbquery.CheckoutResultRow

// Shop may be empty only for an authenticated platform-wide buyer.
func (s Store) Checkout(ctx context.Context, shop, buyer, order, attempt string) (CheckoutResult, error) {
	row, err := s.q.CheckoutResult(ctx, dbquery.CheckoutResultParams{ShopID: shop, BuyerID: buyer, OrderID: order, AttemptID: attempt})
	return CheckoutResult(row), Missing(err)
}
func (s Store) LockVerificationOrder(ctx context.Context, in payments.LockVerificationOrderInput) (payments.LockVerificationOrderRecord, error) {
	v, err := s.q.LockVerificationOrder(ctx, dbquery.LockVerificationOrderParams(in))
	return payments.LockVerificationOrderRecord{Status: v.Status, ShopID: v.ShopID, AcceptedPaymentAttemptID: value.String(v.AcceptedPaymentAttemptID), ExpiresAt: v.ExpiresAt}, Missing(err)
}
