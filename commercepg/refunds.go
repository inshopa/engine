package commercepg

import (
	"context"
	"database/sql"
	"time"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/payments"
)

type RefundRecord dbquery.RefundSellerListRow

func Refund(row RefundRecord) payments.Refund {
	return payments.Refund{
		Provider: row.Provider, ProviderMode: row.ProviderMode,
		ID:                row.ID,
		ShopID:            row.ShopID,
		OrderID:           row.OrderID,
		PaymentAttemptID:  row.PaymentAttemptID,
		Kind:              row.Kind,
		RequestedAmount:   row.RequestedAmountIrr,
		ApprovedAmount:    row.ApprovedAmountIrr,
		ReturnedAmount:    row.ReturnedAmountIrr,
		Reason:            row.Reason,
		SellerResponse:    row.SellerResponse,
		Status:            row.Status,
		SubmittedAt:       row.SubmittedAt,
		ResponseDueAt:     row.ResponseDueAt,
		EscalationDueAt:   row.EscalationDueAt,
		RespondedAt:       refundTime(row.RespondedAt),
		ResponseOverdueAt: refundTime(row.ResponseOverdueAt),
		EscalatedAt:       refundTime(row.EscalatedAt),
		ResolvedAt:        refundTime(row.ResolvedAt),
	}
}

func refundTime(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	return &v.Time
}
func (s Store) BuyerOrder(ctx context.Context, user, order string) (string, error) {
	v, e := s.q.RefundBuyerOrder(ctx, dbquery.RefundBuyerOrderParams{OrderID: order, BuyerID: user})
	return v, Missing(e)
}
func (s Store) SellerRefunds(ctx context.Context, user, shop string, limit, offset int) ([]payments.Refund, error) {
	rows, err := s.q.RefundSellerList(ctx, dbquery.RefundSellerListParams{ShopID: shop, UserID: user, PageLimit: int32(limit), PageOffset: int32(offset)})
	if err != nil {
		return nil, err
	}
	items := make([]payments.Refund, 0, len(rows))
	for _, row := range rows {
		items = append(items, Refund(RefundRecord(row)))
	}
	return items, nil
}
func (s Store) BuyerRefunds(ctx context.Context, user, order string, limit, offset int) ([]payments.Refund, error) {
	rows, err := s.q.RefundBuyerList(ctx, dbquery.RefundBuyerListParams{OrderID: order, BuyerID: user, PageLimit: int32(limit), PageOffset: int32(offset)})
	if err != nil {
		return nil, err
	}
	items := make([]payments.Refund, 0, len(rows))
	for _, row := range rows {
		items = append(items, Refund(RefundRecord(row)))
	}
	return items, nil
}

func (s Store) SellerRefund(ctx context.Context, shop, id string) (payments.Refund, error) {
	row, e := s.q.RefundShopDetail(ctx, dbquery.RefundShopDetailParams{ShopID: shop, RefundID: id})
	return Refund(RefundRecord(row)), e
}

// MarkRefundOverdue is safe to repeat and never changes fulfillment or money.
// Both hosts retain the first detection time. The deadline is response_due_at.
func (s Store) MarkRefundOverdue(ctx context.Context, shop, workflow string) error {
	return s.q.MarkRefundOverdue(ctx, dbquery.MarkRefundOverdueParams{ShopID: shop, WorkflowID: workflow})
}
