package commercepg

import (
	"context"
	"inshopa.ir/engine/core/payments"
	"time"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/value"
)

func (s Store) AdvanceCart(ctx context.Context, in orders.AdvanceCartInput) error {
	return s.q.CommerceAdvanceCart(ctx, dbquery.CommerceAdvanceCartParams(in))
}

func (s Store) CancelOrder(ctx context.Context, in orders.CancelOrderInput) error {
	return s.q.CommerceCancelOrder(ctx, dbquery.CommerceCancelOrderParams(in))
}

func (s Store) ClearCart(ctx context.Context, in orders.ClearCartInput) error {
	return s.q.CommerceClearCart(ctx, dbquery.CommerceClearCartParams(in))
}

func (s Store) CreateCart(ctx context.Context, in orders.CreateCartInput) error {
	return s.q.CommerceCreateCart(ctx, dbquery.CommerceCreateCartParams(in))
}

func (s Store) CreateOrder(ctx context.Context, in orders.CreateOrderInput) error {
	return s.q.CommerceCreateOrder(ctx, dbquery.CommerceCreateOrderParams(in))
}

func (s Store) CreateOrderItem(ctx context.Context, in orders.CreateOrderItemInput) error {
	return s.q.CommerceCreateOrderItem(ctx, dbquery.CommerceCreateOrderItemParams(in))
}

func (s Store) CreateReservation(ctx context.Context, in orders.CreateReservationInput) error {
	return s.q.CommerceCreateReservation(ctx, dbquery.CommerceCreateReservationParams(in))
}

func (s Store) GetCart(ctx context.Context, in orders.GetCartInput) (orders.GetCartRecord, error) {
	v, err := s.q.CommerceGetCart(ctx, dbquery.CommerceGetCartParams(in))
	return orders.GetCartRecord(v), Missing(err)
}

func (s Store) GetCheckoutQuote(ctx context.Context, in orders.GetCheckoutQuoteInput) (orders.GetCheckoutQuoteRecord, error) {
	v, err := s.q.CommerceGetCheckoutQuote(ctx, dbquery.CommerceGetCheckoutQuoteParams(in))
	return orders.GetCheckoutQuoteRecord(v), Missing(err)
}

func (s Store) GetFirstAttempt(ctx context.Context, in orders.GetFirstAttemptInput) (string, error) {
	v, err := s.q.CommerceGetFirstAttempt(ctx, dbquery.CommerceGetFirstAttemptParams(in))
	return v, Missing(err)
}

func (s Store) GetIdempotentOrder(ctx context.Context, in orders.GetIdempotentOrderInput) (orders.GetIdempotentOrderRecord, error) {
	v, err := s.q.CommerceGetIdempotentOrder(ctx, dbquery.CommerceGetIdempotentOrderParams(in))
	return orders.GetIdempotentOrderRecord(v), Missing(err)
}

func (s Store) GetPurchasableVariantProduct(ctx context.Context, in orders.GetPurchasableVariantProductInput) (string, error) {
	v, err := s.q.CommerceGetPurchasableVariantProduct(ctx, dbquery.CommerceGetPurchasableVariantProductParams(in))
	return v, Missing(err)
}

func (s Store) IsFullyRefunded(ctx context.Context, in orders.IsFullyRefundedInput) (bool, error) {
	v, err := s.q.CommerceIsFullyRefunded(ctx, dbquery.CommerceIsFullyRefundedParams(in))
	return v, Missing(err)
}

func (s Store) ListCartItems(ctx context.Context, in orders.ListCartItemsInput) ([]orders.ListCartItemsRecord, error) {
	rows, err := s.q.CommerceListCartItems(ctx, dbquery.CommerceListCartItemsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]orders.ListCartItemsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, orders.ListCartItemsRecord(v))
	}
	return out, nil
}

func (s Store) ListCarts(ctx context.Context, in orders.ListCartsInput) ([]orders.ListCartsRecord, error) {
	rows, err := s.q.CommerceListCarts(ctx, dbquery.CommerceListCartsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]orders.ListCartsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, orders.ListCartsRecord(v))
	}
	return out, nil
}

func (s Store) ListQuoteItems(ctx context.Context, in orders.ListQuoteItemsInput) ([]orders.ListQuoteItemsRecord, error) {
	rows, err := s.q.CommerceListQuoteItems(ctx, dbquery.CommerceListQuoteItemsParams(in))
	if err != nil {
		return nil, err
	}
	out := make([]orders.ListQuoteItemsRecord, 0, len(rows))
	for _, v := range rows {
		out = append(out, orders.ListQuoteItemsRecord(v))
	}
	return out, nil
}

func (s Store) LockBuyerOrderForCancel(ctx context.Context, in orders.LockBuyerOrderForCancelInput) (orders.LockBuyerOrderForCancelRecord, error) {
	v, err := s.q.CommerceLockBuyerOrderForCancel(ctx, dbquery.CommerceLockBuyerOrderForCancelParams(in))
	return orders.LockBuyerOrderForCancelRecord(v), Missing(err)
}

func (s Store) LockBuyerOrderForRetry(ctx context.Context, in orders.LockBuyerOrderForRetryInput) (orders.LockBuyerOrderForRetryRecord, error) {
	v, err := s.q.CommerceLockBuyerOrderForRetry(ctx, dbquery.CommerceLockBuyerOrderForRetryParams(in))
	return orders.LockBuyerOrderForRetryRecord(v), Missing(err)
}

func (s Store) LockCart(ctx context.Context, in orders.LockCartInput) (string, error) {
	v, err := s.q.CommerceLockCart(ctx, dbquery.CommerceLockCartParams(in))
	return v, Missing(err)
}

func (s Store) LockFulfillmentOrder(ctx context.Context, in orders.LockFulfillmentOrderInput) (orders.LockFulfillmentOrderRecord, error) {
	v, err := s.q.CommerceLockFulfillmentOrder(ctx, dbquery.CommerceLockFulfillmentOrderParams(in))
	return orders.LockFulfillmentOrderRecord{
		Status:                   v.Status,
		FulfillmentStatus:        v.FulfillmentStatus,
		AcceptedPaymentAttemptID: value.String(v.AcceptedPaymentAttemptID),
		ShipmentHold:             v.ShipmentHold,
		Tracking:                 v.Tracking,
	}, Missing(err)
}

func (s Store) ReadShipping(ctx context.Context, in orders.ReadShippingInput) (orders.ReadShippingRecord, error) {
	v, err := s.q.CommerceReadShipping(ctx, dbquery.CommerceReadShippingParams(in))
	return orders.ReadShippingRecord(v), Missing(err)
}

func (s Store) RemoveCartItem(ctx context.Context, in orders.RemoveCartItemInput) error {
	return s.q.CommerceRemoveCartItem(ctx, dbquery.CommerceRemoveCartItemParams(in))
}

func (s Store) ReservationsHeld(ctx context.Context, in orders.ReservationsHeldInput) (bool, error) {
	v, err := s.q.CommerceReservationsHeld(ctx, dbquery.CommerceReservationsHeldParams(in))
	return v, Missing(err)
}

func (s Store) SaveQuote(ctx context.Context, in orders.SaveQuoteInput) error {
	return s.q.CommerceSaveQuote(ctx, dbquery.CommerceSaveQuoteParams(in))
}

func (s Store) SetCartItem(ctx context.Context, in orders.SetCartItemInput) error {
	return s.q.CommerceSetCartItem(ctx, dbquery.CommerceSetCartItemParams(in))
}

func (s Store) SetFulfillment(ctx context.Context, in orders.SetFulfillmentInput) error {
	return s.q.CommerceSetFulfillment(ctx, dbquery.CommerceSetFulfillmentParams(in))
}

func (s Store) FindRetryAttempt(ctx context.Context, in orders.FindRetryAttemptInput) (orders.FindRetryAttemptRecord, error) {
	v, err := s.q.PaymentFindRetryAttempt(ctx, dbquery.PaymentFindRetryAttemptParams(in))
	return orders.FindRetryAttemptRecord(v), Missing(err)
}

func (s Store) HasUnfailedAttempt(ctx context.Context, in orders.HasUnfailedAttemptInput) (bool, error) {
	v, err := s.q.PaymentHasUnfailedAttempt(ctx, dbquery.PaymentHasUnfailedAttemptParams(in))
	return v, Missing(err)
}

func (s Store) LastAttemptProvider(ctx context.Context, in orders.LastAttemptProviderInput) (string, error) {
	v, err := s.q.PaymentLastAttemptProvider(ctx, dbquery.PaymentLastAttemptProviderParams(in))
	return v, Missing(err)
}

func (s Store) SetShipping(ctx context.Context, shop string, in orders.ReadShippingRecord) error {
	return s.q.ShopWriteUpdateShipping1(ctx, dbquery.ShopWriteUpdateShipping1Params{ShopID: shop, OriginProvince: in.OriginProvince, OriginCity: in.OriginCity, Coverage: in.Coverage, LocalFeeIrr: in.LocalFeeIrr, OtherFeeIrr: in.OtherFeeIrr})
}

// Cancellation uses the latest attempt regardless of its status.
func (s Store) CancellationAttempt(ctx context.Context, shop, order string) (id, provider string, err error) {
	row, err := s.q.PaymentCancellationAttempt(ctx, dbquery.PaymentCancellationAttemptParams{ShopID: shop, OrderID: order})
	return row.ID, row.Provider, Missing(err)
}

// RefreshAttempt identifies an existing attempt, never an instruction to start payment.
type RefreshAttempt = dbquery.PaymentBuyerRefreshRow

// BuyerRefreshAttempts also supports Cloud account sessions without a shop binding.
// A shop-bound caller must pass the authenticated commerce shop ID.
func (s Store) BuyerRefreshAttempts(ctx context.Context, shop, buyer, order, origin string) ([]RefreshAttempt, error) {
	return s.q.PaymentBuyerRefresh(ctx, dbquery.PaymentBuyerRefreshParams{ShopID: shop, BuyerID: buyer, OrderID: order, OriginalHost: origin})
}

// ExpireReserved runs in the caller's transaction. The release hook uses
// the same locks and host-specific low-stock subscribers as checkout.
func ExpireReserved(ctx context.Context, s interface {
	LockVerificationOrder(context.Context, payments.LockVerificationOrderInput) (payments.LockVerificationOrderRecord, error)
	ExpireOrder(context.Context, payments.ExpireOrderInput) error
	Release(context.Context, string) error
}, id string) error {
	o, err := s.LockVerificationOrder(ctx, payments.LockVerificationOrderInput{OrderID: id})
	if err != nil {
		return err
	}
	return orders.Expire(ctx, o.Status, o.ExpiresAt, time.Now(), func(c context.Context) error { return s.Release(c, id) }, func(c context.Context) error { return s.ExpireOrder(c, payments.ExpireOrderInput{OrderID: id}) })
}
