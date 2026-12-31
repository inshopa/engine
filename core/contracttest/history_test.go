package contracttest

import (
	"context"
	"testing"
	"time"

	"inshopa.ir/engine/core/fault"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/core/value"
)

type historyStore struct{}

func (historyStore) BuyerOrder(_ context.Context, buyer, order string) (string, error) {
	if buyer != "buyer" || order != "order" {
		return "", value.Missing
	}
	return "shop", nil
}
func (historyStore) BuyerRefunds(_ context.Context, user, order string, limit, offset int) ([]payments.Refund, error) {
	return []payments.Refund{{OrderID: order, RequestedAmount: 125}}, nil
}
func (historyStore) SellerRefunds(_ context.Context, user, shop string, limit, offset int) ([]payments.Refund, error) {
	return []payments.Refund{{ShopID: shop, ApprovedAmount: 100}}, nil
}
func TestRefundHistoryScope(t *testing.T) {
	ctx := context.Background()
	open := func(scope payments.RefundScope) (payments.History, error) {
		return payments.OpenHistory(ctx, historyStore{}, scope)
	}
	for _, scope := range []payments.RefundScope{{}, {Actor: "buyer", Order: "order", Shop: "other"}, {Actor: "stranger", Order: "order"}, {Actor: "staff", Seller: true}} {
		if _, e := open(scope); e != fault.RefundOrderNotFound {
			t.Fatal(scope, e)
		}
	}
	for _, scope := range []payments.RefundScope{{Actor: "buyer", Order: "order"}, {Actor: "staff", Shop: "shop", Seller: true}} {
		h, e := open(scope)
		if e != nil {
			t.Fatal(e)
		}
		rows, e := h.List(ctx, 10, 0)
		if e != nil || len(rows) != 1 || rows[0].OrderID != scope.Order || rows[0].ShopID != scope.Shop {
			t.Fatal(rows, e)
		}
	}
}

type retry struct {
	orders.Retry
	deadline         time.Time
	unresolved, held bool
}

func (r retry) Now() time.Time { return instant }
func (r retry) LockBuyerOrderForRetry(context.Context, orders.LockBuyerOrderForRetryInput) (orders.LockBuyerOrderForRetryRecord, error) {
	return orders.LockBuyerOrderForRetryRecord{ShopID: "s", Status: "pending", ExpiresAt: r.deadline, TotalIrr: 125}, nil
}
func (retry) FindRetryAttempt(context.Context, orders.FindRetryAttemptInput) (orders.FindRetryAttemptRecord, error) {
	return orders.FindRetryAttemptRecord{}, value.Missing
}
func (retry) LastAttemptProvider(context.Context, orders.LastAttemptProviderInput) (string, error) {
	return "provider", nil
}
func (retry) Gateway(_ context.Context, shop, method string, amount int64) (string, error) {
	if shop != "s" || method != "provider" || amount != 125 {
		return "", orders.ErrAccess
	}
	return "gateway", nil
}
func (r retry) HasUnfailedAttempt(context.Context, orders.HasUnfailedAttemptInput) (bool, error) {
	return r.unresolved, nil
}
func (r retry) ReservationsHeld(context.Context, orders.ReservationsHeldInput) (bool, error) {
	return r.held, nil
}
func (r retry) Attempt(context.Context, string, string, string, int64, string) (string, error) {
	return "new", nil
}
func TestRetryRechecksHoldAndDeadline(t *testing.T) {
	s := retry{deadline: instant.Add(time.Second), held: true}
	run := func() (string, error) {
		return orders.RetryPayment(context.Background(), s, orders.Buyer{UserID: "buyer", PhoneVerified: true}, "o", "key", "")
	}
	if id, e := run(); e != nil || id != "new" {
		t.Fatal(id, e)
	}
	s.held = false
	if _, e := run(); e != fault.ReservationExpired {
		t.Fatal(e)
	}
	s.held = true
	s.unresolved = true
	if _, e := run(); e != fault.PaymentBeingChecked {
		t.Fatal(e)
	}
	s.unresolved = false
	s.deadline = instant
	if _, e := run(); e != fault.FreshOrderRequired {
		t.Fatal(e)
	}
}
