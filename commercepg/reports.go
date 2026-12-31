package commercepg

import (
	"context"
	"encoding/json"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/reports"
)

// Hosts authorize and resolve the commerce UUID before reading metrics.
func (s Store) Overview(ctx context.Context, shop string) (reports.ShopOverview, error) {
	out := reports.ShopOverview{ShopID: shop, Timezone: "Asia/Tehran", Window: reports.ShopOverviewWindow{Days: 30}}
	row, err := s.q.ReadOverview(ctx, dbquery.ReadOverviewParams{ShopID: shop})
	if err != nil {
		return out, err
	}
	out.GeneratedAt = row.GeneratedAt
	out.Window.StartDate = row.StartDate
	out.Window.EndDate = row.EndDate
	out.Summary.TotalOrders = row.TotalOrders
	out.Summary.ActiveOrders = row.ActiveOrders
	out.Summary.PendingPayment = row.PendingPayment
	out.Summary.ResolutionRequired = row.ResolutionRequired
	out.Summary.ReadyToPrepare = row.ReadyToPrepare
	out.Summary.AwaitingDelivery = row.AwaitingDelivery
	out.Summary.OnHold = row.OnHold
	out.Summary.ClosedAfterPayment = row.ClosedAfterPayment
	out.OrderStatus.Paid = row.Paid
	out.OrderStatus.Cancelled = row.Cancelled
	out.OrderStatus.Expired = row.Expired
	out.PaidFulfillmentStatus.Pending = row.PaidPending
	out.PaidFulfillmentStatus.Processing = row.PaidProcessing
	out.PaidFulfillmentStatus.Shipped = row.PaidShipped
	out.PaidFulfillmentStatus.Delivered = row.PaidDelivered

	out.GeneratedAt = out.GeneratedAt.UTC()
	out.OrderStatus.Pending = out.Summary.PendingPayment
	out.OrderStatus.Resolution = out.Summary.ResolutionRequired
	err = json.Unmarshal(row.DailyBuckets, &out.Daily)
	return out, err
}

type SalesFilter dbquery.ReportShopSalesParams

// Modes are the host's eligible provider modes. Authorization and plan
// checks belong to the caller, on the same snapshot as this read.
func (s Store) Sales(ctx context.Context, in SalesFilter) (json.RawMessage, error) {
	return s.q.ReportShopSales(ctx, dbquery.ReportShopSalesParams(in))
}
