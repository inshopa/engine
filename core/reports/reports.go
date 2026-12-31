// Package reports owns the Tehran reporting calendar and overview model.
package reports

import (
	"errors"
	"time"
)

var ErrDates = errors.New("invalid report dates")

// Date parsing is independent of report metrics. Calendar days use Tehran,
// with an exclusive next-day boundary (not a fixed 24-hour interval).
type Window struct {
	StartDate  string    `json:"start_date"`
	EndDate    string    `json:"end_date"`
	StartsAt   time.Time `json:"-"`
	EndsBefore time.Time `json:"-"`
}

func Calendar(first, last string, explicit bool, now time.Time) (Window, error) {
	zone, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		return Window{}, err
	}
	local := now.In(zone)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	start, end := today.AddDate(0, 0, -29), today
	if explicit {
		start, err = time.ParseInLocation(time.DateOnly, first, zone)
		if err != nil {
			return Window{}, ErrDates
		}
		end, err = time.ParseInLocation(time.DateOnly, last, zone)
		if err != nil {
			return Window{}, ErrDates
		}
	}
	if start.After(end) || end.After(today) || end.After(start.AddDate(0, 0, 365)) {
		return Window{}, ErrDates
	}
	return Window{start.Format(time.DateOnly), end.Format(time.DateOnly), start.UTC(), end.AddDate(0, 0, 1).UTC()}, nil
}

type ShopOverviewSummary struct {
	TotalOrders        int64 `json:"total_orders"`
	ActiveOrders       int64 `json:"active_orders"`
	PendingPayment     int64 `json:"pending_payment"`
	ResolutionRequired int64 `json:"resolution_required"`
	ReadyToPrepare     int64 `json:"ready_to_prepare"`
	AwaitingDelivery   int64 `json:"awaiting_delivery"`
	OnHold             int64 `json:"on_hold"`
	ClosedAfterPayment int64 `json:"closed_after_payment"`
}

type ShopOverviewOrderStatus struct {
	Pending    int64 `json:"pending"`
	Paid       int64 `json:"paid"`
	Resolution int64 `json:"resolution"`
	Cancelled  int64 `json:"cancelled"`
	Expired    int64 `json:"expired"`
}

type ShopOverviewFulfillment struct {
	Pending    int64 `json:"pending"`
	Processing int64 `json:"processing"`
	Shipped    int64 `json:"shipped"`
	Delivered  int64 `json:"delivered"`
}

type ShopOverviewDay struct {
	Date                string `json:"date"`
	OrdersCreated       int64  `json:"orders_created"`
	CurrentlyPaidOrders int64  `json:"currently_paid_orders"`
}

type ShopOverviewWindow struct {
	Days      int    `json:"days"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

type ShopOverview struct {
	ShopID                string                  `json:"shop_id"`
	GeneratedAt           time.Time               `json:"generated_at"`
	Timezone              string                  `json:"timezone"`
	Window                ShopOverviewWindow      `json:"window"`
	Summary               ShopOverviewSummary     `json:"summary"`
	OrderStatus           ShopOverviewOrderStatus `json:"order_status"`
	PaidFulfillmentStatus ShopOverviewFulfillment `json:"paid_fulfillment_status"`
	Daily                 []ShopOverviewDay       `json:"daily"`
}
