package payments

import (
	"context"
	"errors"
	"time"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/value"
)

type Refund struct {
	Provider          string     `json:"provider"`
	ProviderMode      string     `json:"provider_mode"`
	ID                string     `json:"id"`
	ShopID            string     `json:"shop_id"`
	OrderID           string     `json:"order_id"`
	PaymentAttemptID  string     `json:"payment_attempt_id"`
	Kind              string     `json:"kind"`
	RequestedAmount   int64      `json:"requested_amount_irr"`
	ApprovedAmount    int64      `json:"approved_amount_irr"`
	ReturnedAmount    int64      `json:"returned_amount_irr"`
	Reason            string     `json:"reason"`
	SellerResponse    string     `json:"seller_response"`
	Status            string     `json:"status"`
	SubmittedAt       time.Time  `json:"submitted_at"`
	ResponseDueAt     time.Time  `json:"response_due_at"`
	EscalationDueAt   time.Time  `json:"escalation_due_at"` // Deprecated historical storage; never schedules platform review.
	RespondedAt       *time.Time `json:"responded_at"`
	ResponseOverdueAt *time.Time `json:"response_overdue_at"`
	EscalatedAt       *time.Time `json:"escalated_at"`
	ResolvedAt        *time.Time `json:"resolved_at"`
}

// RefundScope comes from the authenticated host. Staff must have a shop
// grant. Buyer histories require both an account and an owned order.
type RefundScope struct {
	Actor, Shop, Order string
	Seller             bool
}
type RefundReader interface {
	BuyerOrder(context.Context, string, string) (string, error)
	BuyerRefunds(context.Context, string, string, int, int) ([]Refund, error)
	SellerRefunds(context.Context, string, string, int, int) ([]Refund, error)
}

// OpenHistory first authorizes the target. Callers can then parse page
// options without exposing validation details for an inaccessible order.
type History struct {
	reader RefundReader
	scope  RefundScope
}

func OpenHistory(ctx context.Context, r RefundReader, scope RefundScope) (History, error) {
	if scope.Actor == "" {
		return History{}, fault.RefundOrderNotFound
	}
	if scope.Seller {
		if scope.Shop == "" || scope.Order != "" {
			return History{}, fault.RefundOrderNotFound
		}
	} else {
		if scope.Order == "" {
			return History{}, fault.RefundOrderNotFound
		}
		shop, err := r.BuyerOrder(ctx, scope.Actor, scope.Order)
		if errors.Is(err, value.Missing) {
			return History{}, fault.RefundOrderNotFound
		}
		if err != nil {
			return History{}, err
		}
		if err = buyerScope(Buyer{UserID: scope.Actor, ShopID: scope.Shop}, shop); err != nil {
			return History{}, err
		}
	}
	return History{reader: r, scope: scope}, nil
}
func (h History) List(ctx context.Context, limit, offset int) ([]Refund, error) {
	if h.reader == nil {
		return nil, fault.RefundOrderNotFound
	}
	if h.scope.Seller {
		return h.reader.SellerRefunds(ctx, h.scope.Actor, h.scope.Shop, limit, offset)
	}
	return h.reader.BuyerRefunds(ctx, h.scope.Actor, h.scope.Order, limit, offset)
}
