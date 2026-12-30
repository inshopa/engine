package host

import (
	"encoding/json"
	"net/http"
	"time"
)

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

func (r *request) overview(w http.ResponseWriter) {
	out := ShopOverview{ShopID: r.shop, Timezone: "Asia/Tehran", Window: ShopOverviewWindow{Days: 30}}
	var daily []byte
	err := r.DB.QueryRowContext(r.Context(), `
WITH
clock AS (SELECT transaction_timestamp() AS as_of),
dates AS (SELECT as_of,(as_of AT TIME ZONE 'Asia/Tehran')::date AS today FROM clock),
owned_shop AS (SELECT commerce_id AS id FROM shops WHERE id=$1),
scoped_orders AS MATERIALIZED (
 SELECT o.status,o.fulfillment_status,o.shipment_hold,o.created_at,
   (EXISTS(SELECT 1 FROM refund_requests r WHERE r.shop_id=o.shop_id AND r.order_id=o.id AND r.kind='cancellation' AND r.status='completed')
    OR COALESCE((SELECT COALESCE(sum(r.amount_irr),0) >= (SELECT c.amount_irr FROM verified_charges c WHERE c.attempt_id=o.accepted_payment_attempt_id)
                 FROM refund_outcomes r WHERE r.payment_attempt_id=o.accepted_payment_attempt_id),false)) AS closed_after_payment
 FROM orders o JOIN owned_shop s ON s.id=o.shop_id
),
totals AS (
 SELECT count(*) AS total_orders,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status<>'delivered' AND NOT closed_after_payment) AS active_orders,
 count(*) FILTER(WHERE status='pending') AS pending_payment,
 count(*) FILTER(WHERE status='resolution') AS resolution_required,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status IN ('pending','processing') AND NOT shipment_hold AND NOT closed_after_payment) AS ready_to_prepare,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='shipped' AND NOT shipment_hold AND NOT closed_after_payment) AS awaiting_delivery,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status<>'delivered' AND shipment_hold AND NOT closed_after_payment) AS on_hold,
 count(*) FILTER(WHERE status='paid' AND closed_after_payment) AS closed_after_payment,
 count(*) FILTER(WHERE status='paid') AS paid,
 count(*) FILTER(WHERE status='cancelled') AS cancelled,
 count(*) FILTER(WHERE status='expired') AS expired,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='pending' AND NOT closed_after_payment) AS paid_pending,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='processing' AND NOT closed_after_payment) AS paid_processing,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='shipped' AND NOT closed_after_payment) AS paid_shipped,
 count(*) FILTER(WHERE status='paid' AND fulfillment_status='delivered' AND NOT closed_after_payment) AS paid_delivered
 FROM scoped_orders
),
daily_counts AS (
 SELECT (o.created_at AT TIME ZONE 'Asia/Tehran')::date AS day,count(*) AS orders_created,
        count(*) FILTER(WHERE o.status='paid') AS currently_paid_orders
 FROM scoped_orders o CROSS JOIN dates d
 WHERE o.created_at >= ((d.today-29)::timestamp AT TIME ZONE 'Asia/Tehran') AND o.created_at <= d.as_of
 GROUP BY (o.created_at AT TIME ZONE 'Asia/Tehran')::date
),
daily AS (
 SELECT jsonb_agg(jsonb_build_object('date',to_char(d.today-i,'YYYY-MM-DD'),'orders_created',COALESCE(c.orders_created,0),
     'currently_paid_orders',COALESCE(c.currently_paid_orders,0)) ORDER BY i DESC) AS buckets
 FROM dates d CROSS JOIN generate_series(0,29) AS i LEFT JOIN daily_counts c ON c.day=d.today-i
)
SELECT d.as_of::timestamptz AS generated_at,to_char(d.today-29,'YYYY-MM-DD')::text AS start_date,to_char(d.today,'YYYY-MM-DD')::text AS end_date,
 t.total_orders,t.active_orders,t.pending_payment,t.resolution_required,t.ready_to_prepare,t.awaiting_delivery,t.on_hold,t.closed_after_payment,
 t.paid,t.cancelled,t.expired,t.paid_pending,t.paid_processing,t.paid_shipped,t.paid_delivered,daily.buckets::jsonb AS daily_buckets
FROM owned_shop CROSS JOIN dates d CROSS JOIN totals t CROSS JOIN daily`, r.shop).Scan(&out.GeneratedAt, &out.Window.StartDate, &out.Window.EndDate, &out.Summary.TotalOrders, &out.Summary.ActiveOrders, &out.Summary.PendingPayment, &out.Summary.ResolutionRequired, &out.Summary.ReadyToPrepare, &out.Summary.AwaitingDelivery, &out.Summary.OnHold, &out.Summary.ClosedAfterPayment, &out.OrderStatus.Paid, &out.OrderStatus.Cancelled, &out.OrderStatus.Expired, &out.PaidFulfillmentStatus.Pending, &out.PaidFulfillmentStatus.Processing, &out.PaidFulfillmentStatus.Shipped, &out.PaidFulfillmentStatus.Delivered, &daily)
	if err == nil {
		err = json.Unmarshal(daily, &out.Daily)
	}
	if err != nil {
		fail(w, r.Request, err)
		return
	}
	out.OrderStatus.Pending = out.Summary.PendingPayment
	out.OrderStatus.Resolution = out.Summary.ResolutionRequired
	send(w, 200, out)
}
