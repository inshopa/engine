package payments

import (
	"context"
	"time"

	"inshopa.ir/engine/core/value"
)

type Settlement interface {
	Now() time.Time
	AcceptPayment(ctx context.Context, in AcceptPaymentInput) error
	ConsumeReservations(ctx context.Context, in ConsumeReservationsInput) error
	ExpireOrder(ctx context.Context, in ExpireOrderInput) error
	MarkResolution(ctx context.Context, in MarkResolutionInput) error
	PaymentHolds(ctx context.Context, in ReservationsHeldInput) (bool, error)
	ChargeRecorded(ctx context.Context, in ChargeRecordedInput) (bool, error)
	CreateVerifiedCharge(ctx context.Context, in CreateVerifiedChargeInput) error
	LockAttemptAmount(ctx context.Context, in LockAttemptAmountInput) (LockAttemptAmountRecord, error)
	LockVerificationOrder(ctx context.Context, in LockVerificationOrderInput) (LockVerificationOrderRecord, error)
	MarkFailedReference(ctx context.Context, in MarkFailedReferenceInput) error
	MarkUnknown(ctx context.Context, in MarkUnknownInput) error
	MarkVerified(ctx context.Context, in MarkVerifiedInput) error
	ReadAttemptOrder(ctx context.Context, in ReadAttemptOrderInput) (string, error)
	NewID() string
	Release(context.Context, string) error
	Reacquire(context.Context, string) (bool, error)
	Paid(context.Context, string, string, string, string) error
	Resolution(context.Context, string, string) error
	Verified(context.Context, string, string, string, int64) error
}
type RequestStore interface {
	ActiveRequest(ctx context.Context, in ActiveRequestInput) (bool, error)
	CreateRequest(ctx context.Context, in CreateRequestInput) error
	CreateWorkflow(ctx context.Context, in CreateWorkflowInput) (time.Time, error)
	HoldShipment(ctx context.Context, in HoldShipmentInput) error
	RequestChargeLock(ctx context.Context, in RequestChargeLockInput) (int64, error)
	RequestOrderLock(ctx context.Context, in RequestOrderLockInput) (RequestOrderLockRecord, error)
	RequestReplay(ctx context.Context, in RequestReplayInput) (RequestReplayRecord, error)
	ReturnedTotal(ctx context.Context, in ReturnedTotalInput) (string, error)
	Deadline(context.Context, string, string, time.Time) error
}
type UpdateStore interface {
	AcceptedAttemptLock(ctx context.Context, in AcceptedAttemptLockInput) (value.String, error)
	ConsumedQuantity(ctx context.Context, in ConsumedQuantityInput) (string, error)
	CreateOutcome(ctx context.Context, in CreateOutcomeInput) (int64, error)
	CreateStockAdjustment(ctx context.Context, in CreateStockAdjustmentInput) error
	IncrementItemRestocked(ctx context.Context, in IncrementItemRestockedInput) error
	ItemLock(ctx context.Context, in ItemLockInput) (ItemLockRecord, error)
	OrderID(ctx context.Context, in OrderIDInput) (string, error)
	OutcomeChargeLock(ctx context.Context, in OutcomeChargeLockInput) (OutcomeChargeLockRecord, error)
	OutcomeReplay(ctx context.Context, in OutcomeReplayInput) (OutcomeReplayRecord, error)
	ReferenceExists(ctx context.Context, in ReferenceExistsInput) (bool, error)
	RefreshShipmentHold(ctx context.Context, in RefreshShipmentHoldInput) error
	RequestLock(ctx context.Context, in RequestLockInput) (RequestLockRecord, error)
	RespondWorkflow(ctx context.Context, in RespondWorkflowInput) error
	RestockVariant(ctx context.Context, in RestockVariantInput) (int64, error)
	ReturnedTotalForOutcome(ctx context.Context, in ReturnedTotalForOutcomeInput) (string, error)
	UpdateRequest(ctx context.Context, in UpdateRequestInput) error
	Audit(context.Context, string, string, any) error
	Changed(context.Context, string) error
	NewID() string
}
type WithdrawStore interface {
	RefreshShipmentHold(ctx context.Context, in RefreshShipmentHoldInput) error
	ResolveWorkflow(ctx context.Context, in ResolveWorkflowInput) error
	WithdrawOrderLock(ctx context.Context, in WithdrawOrderLockInput) (string, error)
	WithdrawRequest(ctx context.Context, in WithdrawRequestInput) error
	WithdrawRequestLock(ctx context.Context, in WithdrawRequestLockInput) (WithdrawRequestLockRecord, error)
	Audit(context.Context, string, string, any) error
}
type AcceptPaymentInput struct {
	AttemptID value.String
	OrderID   string
}

type ConsumeReservationsInput struct {
	OrderID string
}

type ExpireOrderInput struct {
	OrderID string
}

type MarkResolutionInput struct {
	OrderID string
}

type ReservationsHeldInput struct {
	OrderID string
}

type ChargeRecordedInput struct {
	AttemptID string
}

type CreateVerifiedChargeInput struct {
	ChargeID    string
	AmountIrr   int64
	Disposition string
	AttemptID   string
}

type LockAttemptAmountInput struct {
	AttemptID string
}

type LockAttemptAmountRecord struct {
	Status            string
	ExpectedAmountIrr int64
	ProviderReference value.String
	Provider          string
}

type LockVerificationOrderInput struct {
	OrderID string
}

type LockVerificationOrderRecord struct {
	Status                   string
	ShopID                   string
	AcceptedPaymentAttemptID value.String
	ExpiresAt                time.Time
	OwnerUserID              string
}

type MarkFailedReferenceInput struct {
	Reference value.String
	AttemptID string
}

type MarkUnknownInput struct {
	AttemptID string
}

type MarkVerifiedInput struct {
	Reference value.String
	AttemptID string
}

type ReadAttemptOrderInput struct {
	AttemptID string
}

type AcceptedAttemptLockInput struct {
	OrderID string
	ShopID  string
}

type ActiveRequestInput struct {
	AttemptID string
}

type ConsumedQuantityInput struct {
	ItemID string
	ShopID string
}

type CreateOutcomeInput struct {
	ID        string
	ShopID    string
	OrderID   string
	RefundID  string
	AttemptID string
	ActorID   string
	Amount    int64
	Namespace string
	Reference string
	Key       string
	Hash      string
}

type CreateRequestInput struct {
	ID        string
	ShopID    string
	OrderID   string
	AttemptID string
	BuyerID   string
	Key       string
	Hash      string
	Amount    int64
	Reason    string
	Kind      string
}

type CreateStockAdjustmentInput struct {
	ID        string
	ShopID    string
	OrderID   string
	OutcomeID string
	ItemID    string
	VariantID string
	Quantity  int64
}

type CreateWorkflowInput struct {
	ID       string
	ShopID   string
	OrderID  string
	RefundID string
}

type HoldShipmentInput struct {
	OrderID string
}

type IncrementItemRestockedInput struct {
	Quantity int64
	ItemID   string
}

type ItemLockInput struct {
	ItemID  string
	OrderID string
	ShopID  string
}

type ItemLockRecord struct {
	VariantID         string
	Quantity          int64
	RestockedQuantity int64
}

type OrderIDInput struct {
	RefundID string
	ShopID   string
}

type OutcomeChargeLockInput struct {
	AttemptID string
	ShopID    string
	OrderID   string
}

type OutcomeChargeLockRecord struct {
	AmountIrr   int64
	Disposition string
}

type OutcomeReplayInput struct {
	ShopID string
	Key    string
}

type OutcomeReplayRecord struct {
	ID          string
	RequestHash string
}

type ReferenceExistsInput struct {
	ShopID    string
	Namespace string
	Reference string
}

type RefreshShipmentHoldInput struct {
	OrderID string
}

type RequestChargeLockInput struct {
	AttemptID string
	OrderID   string
	ShopID    string
}

type RequestLockInput struct {
	RefundID string
	ShopID   string
}

type RequestLockRecord struct {
	PaymentAttemptID   string
	Status             string
	Kind               string
	RequestedAmountIrr int64
	ApprovedAmountIrr  int64
	ReturnedAmountIrr  int64
}

type RequestOrderLockInput struct {
	OrderID string
	BuyerID string
}

type RequestOrderLockRecord struct {
	ShopID                   string
	AcceptedPaymentAttemptID value.String
	FulfillmentStatus        string
}

type RequestReplayInput struct {
	BuyerID string
	OrderID string
	Key     string
}

type RequestReplayRecord struct {
	ID          string
	RequestHash string
}

type ResolveWorkflowInput struct {
	RefundID string
}

type RespondWorkflowInput struct {
	Returned  int64
	Requested int64
	RefundID  string
}

type RestockVariantInput struct {
	Quantity  int64
	VariantID string
	ShopID    string
}

type ReturnedTotalInput struct {
	AttemptID string
}

type ReturnedTotalForOutcomeInput struct {
	AttemptID string
}

type UpdateRequestInput struct {
	Status   string
	Approved int64
	Returned int64
	Response string
	RefundID string
}

type WithdrawOrderLockInput struct {
	OrderID string
	BuyerID string
}

type WithdrawRequestInput struct {
	RefundID string
}

type WithdrawRequestLockInput struct {
	RefundID string
	OrderID  string
}

type WithdrawRequestLockRecord struct {
	Kind   string
	Status string
}
