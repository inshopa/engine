package payments

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

type Request struct {
	PaymentAttemptID string `json:"payment_attempt_id"`
	Kind             string `json:"kind,omitempty"`
	Amount           int64  `json:"requested_amount_irr"`
	Reason           string `json:"reason"`
}
type Restock struct {
	OrderItemID string `json:"order_item_id"`
	Quantity    int64  `json:"quantity"`
}
type Update struct {
	Action            string    `json:"action"`
	Response          string    `json:"response"`
	ApprovedAmount    int64     `json:"approved_amount_irr"`
	ReturnedAmount    int64     `json:"returned_amount_irr"`
	ExternalNamespace string    `json:"external_namespace"`
	ExternalReference string    `json:"external_reference"`
	Restock           []Restock `json:"restock"`
}

func Validate(in Update) error {
	if !textOK(in.Response, 3, 2000) {
		return fault.SellerResponseRequired
	}
	switch in.Action {
	case "respond", "approve", "reject":
		if len(in.Restock) > 0 || in.ReturnedAmount != 0 || in.ExternalReference != "" || in.ExternalNamespace != "" {
			return fault.SeparateReturnRequired
		}
	case "record_return":
		if in.ReturnedAmount <= 0 || !textOK(in.ExternalNamespace, 3, 100) || !textOK(in.ExternalReference, 3, 200) {
			return fault.RefundOutcomeRequired
		}
	default:
		return fault.InvalidRefundAction
	}
	if len(in.Restock) > 100 {
		return fault.TooManyRestockItems
	}
	seen := map[string]bool{}
	for _, item := range in.Restock {
		if !validID.MatchString(item.OrderItemID) || item.Quantity <= 0 || seen[item.OrderItemID] {
			return fault.InvalidRestockItems
		}
		seen[item.OrderItemID] = true
	}
	return nil
}

type RefundResult struct {
	ID       string
	Replayed bool
}
type Buyer struct{ UserID, ShopID string }

func textOK(raw string, min, max int) bool {
	v := strings.TrimSpace(raw)
	return len([]rune(v)) >= min && len([]rune(v)) <= max && !strings.ContainsRune(v, 0)
}
func number(v string, e error) (int64, error) {
	if e != nil {
		return 0, e
	}
	return strconv.ParseInt(v, 10, 64)
}
func (body *Request) Normalize() error {
	// Keep omitted kind stable for existing clients and their idempotency hashes.
	if body.Kind == "refund" {
		body.Kind = ""
	}
	if body.Kind != "" && body.Kind != "cancellation" {
		return fault.RefundKindInvalid
	}
	if body.PaymentAttemptID != "" {
		if !validID.MatchString(body.PaymentAttemptID) {
			return fault.PaymentInvalid
		}
	}
	if body.Amount <= 0 || !textOK(body.Reason, 3, 2000) {
		return fault.RefundInputInvalid
	}

	return nil
}

var validID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func buyerScope(p Buyer, shopID string) error {
	if p.ShopID != "" && p.ShopID != shopID {
		return fault.RefundOrderNotFound
	}
	return nil
}

// FitsRefund includes outstanding reservations in committed, but only
// completed returns belong to the financial reporting ledger.
func FitsRefund(charge, committed, requested int64) bool {
	return requested > 0 && committed >= 0 && committed <= charge && requested <= charge-committed
}

func RequestRefund(ctx context.Context, store RequestStore, p Buyer, oid, key, fingerprint, rid, wid string, body Request) (RefundResult, error) {
	if err := body.Normalize(); err != nil {
		return RefundResult{}, err
	}
	replayed := false
	err := func() error {
		var sid, fulfillment string
		var accepted value.String
		refundRequestOrderLock, queryErr := store.RequestOrderLock(ctx, RequestOrderLockInput{OrderID: oid, BuyerID: p.UserID})
		sid, accepted, fulfillment = refundRequestOrderLock.ShopID, refundRequestOrderLock.AcceptedPaymentAttemptID, refundRequestOrderLock.FulfillmentStatus
		err := queryErr
		if errors.Is(err, value.Missing) {
			return fault.RefundOrderNotFound
		}
		if err != nil {
			return err
		}
		if err := buyerScope(p, sid); err != nil {
			return err
		}
		var previousID, previousHash string
		refundRequestReplay, queryErr := store.RequestReplay(ctx, RequestReplayInput{BuyerID: p.UserID, OrderID: oid, Key: key})
		previousID, previousHash = refundRequestReplay.ID, refundRequestReplay.RequestHash
		err = queryErr
		if err == nil {
			if previousHash != fingerprint {
				return fault.RequestKeyConflict
			}
			rid = previousID
			replayed = true
			return nil
		}
		if !errors.Is(err, value.Missing) {
			return err
		}
		attemptID := body.PaymentAttemptID
		if attemptID == "" && accepted.Valid {
			attemptID = accepted.String
		}
		if attemptID == "" {
			return fault.PaymentUnresolved
		}
		charge, err := store.RequestChargeLock(ctx, RequestChargeLockInput{AttemptID: attemptID, OrderID: oid, ShopID: sid})
		if errors.Is(err, value.Missing) {
			return fault.VerifiedChargeMissing
		}
		if err != nil {
			return err
		}
		returned, err := number(store.ReturnedTotal(ctx, ReturnedTotalInput{AttemptID: attemptID}))
		if err != nil {
			return err
		}
		if !FitsRefund(charge, returned, body.Amount) {
			return fault.RequestExceedsBalance
		}
		kind := "refund"
		if body.Kind == "cancellation" {
			kind = "cancellation"
			if fulfillment == "shipped" || fulfillment == "delivered" {
				return fault.OrderAlreadyShipped
			}
			if !accepted.Valid || accepted.String != attemptID || body.Amount != charge-returned {
				return fault.CancellationPaymentInvalid
			}
		}
		active, err := store.ActiveRequest(ctx, ActiveRequestInput{AttemptID: attemptID})
		if err != nil {
			return err
		}
		if active {
			return fault.RefundAlreadyOpen
		}
		if err = store.CreateRequest(ctx, CreateRequestInput{ID: rid, ShopID: sid, OrderID: oid, AttemptID: attemptID, BuyerID: p.UserID, Key: key, Hash: fingerprint, Amount: body.Amount, Reason: strings.TrimSpace(body.Reason), Kind: kind}); err != nil {
			return err
		}
		if kind == "cancellation" {
			// Write the same locked order row as fulfillment. A competing replica
			// must observe this hold or retry its stale serializable transaction.
			if err = store.HoldShipment(ctx, HoldShipmentInput{OrderID: oid}); err != nil {
				return err
			}
		}
		responseDue, err := store.CreateWorkflow(ctx, CreateWorkflowInput{ID: wid, ShopID: sid, OrderID: oid, RefundID: rid})
		if err != nil {
			return err
		}

		return store.Deadline(ctx, sid, wid, responseDue)
	}()
	if err != nil {
		return RefundResult{}, err
	}
	return RefundResult{rid, replayed}, nil
}
func UpdateRefund(ctx context.Context, store UpdateStore, actor, sid, rid, key, fingerprint, outcomeID string, in Update) (RefundResult, error) {
	if e := Validate(in); e != nil {
		return RefundResult{}, e
	}
	replayed := false
	err := func() error {
		oid, err := store.OrderID(ctx, OrderIDInput{RefundID: rid, ShopID: sid})
		if errors.Is(err, value.Missing) {
			return fault.RefundRequestNotFound
		}
		if err != nil {
			return err
		}
		accepted, err := store.AcceptedAttemptLock(ctx, AcceptedAttemptLockInput{OrderID: oid, ShopID: sid})
		if err != nil {
			return err
		}
		var attempt, status, kind string
		var requested, approved, returned int64
		refundRequestLock, queryErr := store.RequestLock(ctx, RequestLockInput{RefundID: rid, ShopID: sid})
		attempt, status, kind, requested, approved, returned = refundRequestLock.PaymentAttemptID, refundRequestLock.Status, refundRequestLock.Kind, refundRequestLock.RequestedAmountIrr, refundRequestLock.ApprovedAmountIrr, refundRequestLock.ReturnedAmountIrr
		if err = queryErr; err != nil {
			return err
		}
		if in.Action == "record_return" {
			var previousID, previousHash string
			refundOutcomeReplay, queryErr := store.OutcomeReplay(ctx, OutcomeReplayInput{ShopID: sid, Key: key})
			previousID, previousHash = refundOutcomeReplay.ID, refundOutcomeReplay.RequestHash
			err := queryErr
			if err == nil {
				if previousHash != fingerprint {
					return fault.RequestKeyConflict
				}
				outcomeID = previousID
				replayed = true
				return nil
			}
			if !errors.Is(err, value.Missing) {
				return err
			}
		}
		switch in.Action {
		case "respond":
			if status == "withdrawn" {
				return fault.CancellationAlreadyWithdrawn
			}
		case "approve":
			if status != "requested" && status != "approved" {
				return fault.RefundApprovalForbidden
			}
			if in.ApprovedAmount <= 0 || in.ApprovedAmount > requested || in.ApprovedAmount < returned {
				return fault.InvalidApprovedAmount
			}
			approved = in.ApprovedAmount
			status = "approved"
		case "reject":
			if kind == "cancellation" && status == "approved" {
				return fault.CancellationApprovalFinal
			}
			if returned > 0 || status == "completed" || status == "withdrawn" {
				return fault.RefundAlreadyReturned
			}
			status = "rejected"
		case "record_return":
			if status != "approved" {
				return fault.RefundApprovalRequired
			}
			if in.ReturnedAmount > approved-returned {
				return fault.ReturnExceedsApproval
			}
			var charge int64
			var disposition string
			refundOutcomeChargeLock, queryErr := store.OutcomeChargeLock(ctx, OutcomeChargeLockInput{AttemptID: attempt, ShopID: sid, OrderID: oid})
			charge, disposition = refundOutcomeChargeLock.AmountIrr, refundOutcomeChargeLock.Disposition
			if err := queryErr; err != nil {
				return err
			}
			totalReturned, err := number(store.ReturnedTotalForOutcome(ctx, ReturnedTotalForOutcomeInput{AttemptID: attempt}))
			if err != nil {
				return err
			}
			if !FitsRefund(charge, totalReturned, in.ReturnedAmount) {
				return fault.RefundExceedsPayment
			}
			duplicate, err := store.ReferenceExists(ctx, ReferenceExistsInput{ShopID: sid, Namespace: in.ExternalNamespace, Reference: in.ExternalReference})
			if err != nil {
				return err
			}
			if duplicate {
				return fault.ConflictingRefundEvidence
			}
			if len(in.Restock) > 0 && (!accepted.Valid || accepted.String != attempt || disposition != "accepted") {
				return fault.NoSoldStock
			}
			result, err := store.CreateOutcome(ctx, CreateOutcomeInput{ID: outcomeID, ShopID: sid, OrderID: oid, RefundID: rid, AttemptID: attempt, ActorID: actor, Amount: in.ReturnedAmount, Namespace: in.ExternalNamespace, Reference: in.ExternalReference, Key: key, Hash: fingerprint})
			if err != nil {
				return err
			}
			if result != 1 {
				return fault.DuplicateRefundReference
			}
			// Lock each item in a stable order. A separate request cannot return
			// the same sold unit twice, including concurrent partial refunds.
			sorted := append([]Restock(nil), in.Restock...)
			sort.Slice(sorted, func(i, j int) bool { return sorted[i].OrderItemID < sorted[j].OrderItemID })
			for _, item := range sorted {
				var variantID string
				var quantity, restocked int64
				refundItemLock, queryErr := store.ItemLock(ctx, ItemLockInput{ItemID: item.OrderItemID, OrderID: oid, ShopID: sid})
				variantID, quantity, restocked = refundItemLock.VariantID, refundItemLock.Quantity, refundItemLock.RestockedQuantity
				err := queryErr
				if errors.Is(err, value.Missing) {
					return fault.RestockItemInvalid
				}
				if err != nil {
					return err
				}
				if item.Quantity > quantity-restocked {
					return fault.RestockExceeded
				}
				consumed, err := number(store.ConsumedQuantity(ctx, ConsumedQuantityInput{ItemID: item.OrderItemID, ShopID: sid}))
				if err != nil {
					return err
				}
				if item.Quantity > consumed-restocked {
					return fault.RestockExceedsConsumed
				}
				if err := store.IncrementItemRestocked(ctx, IncrementItemRestockedInput{Quantity: item.Quantity, ItemID: item.OrderItemID}); err != nil {
					return err
				}

				result, err := store.RestockVariant(ctx, RestockVariantInput{VariantID: variantID, Quantity: item.Quantity, ShopID: sid})
				if err == nil && result != 0 {
					err = store.Changed(ctx, variantID)
				}
				if err != nil {
					return err
				}
				if result != 1 {
					return fault.RestockCapacityExceeded
				}
				if err := store.CreateStockAdjustment(ctx, CreateStockAdjustmentInput{ID: store.NewID(), ShopID: sid, OrderID: oid, OutcomeID: outcomeID, ItemID: item.OrderItemID, VariantID: variantID, Quantity: item.Quantity}); err != nil {
					return err
				}
			}
			returned += in.ReturnedAmount
			if returned == approved {
				status = "completed"
			}
		}
		if err := store.UpdateRequest(ctx, UpdateRequestInput{Status: status, Approved: approved, Returned: returned, Response: strings.TrimSpace(in.Response), RefundID: rid}); err != nil {
			return err
		}
		if err := store.RefreshShipmentHold(ctx, RefreshShipmentHoldInput{OrderID: oid}); err != nil {
			return err
		}
		// A seller reply does not restart either original clock. Rejection is
		// still financially unresolved; only recorded return resolves it.
		if err := store.RespondWorkflow(ctx, RespondWorkflowInput{Returned: returned, Requested: requested, RefundID: rid}); err != nil {
			return err
		}
		return store.Audit(ctx, "refund."+in.Action, rid, map[string]any{"outcome_id": outcomeID, "amount_irr": in.ReturnedAmount, "restocked_items": len(in.Restock)})

	}()
	if err != nil {
		return RefundResult{}, err
	}
	return RefundResult{outcomeID, replayed}, nil
}
func Withdraw(ctx context.Context, store WithdrawStore, p Buyer, oid, rid string) error {
	sid, err := store.WithdrawOrderLock(ctx, WithdrawOrderLockInput{OrderID: oid, BuyerID: p.UserID})
	if err != nil {
		if errors.Is(err, value.Missing) {
			return fault.RefundOrderNotFound
		}
		return err
	}
	if err := buyerScope(p, sid); err != nil {
		return err
	}
	var kind, status string
	refundWithdrawRequestLock, queryErr := store.WithdrawRequestLock(ctx, WithdrawRequestLockInput{RefundID: rid, OrderID: oid})
	kind, status = refundWithdrawRequestLock.Kind, refundWithdrawRequestLock.Status
	if err := queryErr; err != nil {
		if errors.Is(err, value.Missing) {
			return fault.RefundRequestNotFound
		}
		return err
	}
	if kind != "cancellation" || (status != "requested" && status != "withdrawn") {
		return fault.CancellationWithdrawalInvalid
	}
	if status == "withdrawn" {
		return nil
	}
	if err := store.WithdrawRequest(ctx, WithdrawRequestInput{RefundID: rid}); err != nil {
		return err
	}
	if err := store.RefreshShipmentHold(ctx, RefreshShipmentHoldInput{OrderID: oid}); err != nil {
		return err
	}
	if err := store.ResolveWorkflow(ctx, ResolveWorkflowInput{RefundID: rid}); err != nil {
		return err
	}
	return store.Audit(ctx, "refund.withdraw", rid, nil)
}
