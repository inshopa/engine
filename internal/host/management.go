package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core"
	"inshopa.ir/engine/core/catalog"
	"inshopa.ir/engine/core/inventory"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/core/value"
	"inshopa.ir/engine/management"
)

func problem(status int, code, key string) error {
	return &management.Problem{Status: status, Code: code, Key: key}
}
func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var p *management.Problem
	var pg *pq.Error
	switch {
	case errors.As(err, &p):
	case management.Describe(err) != nil:
		p = management.Describe(err)
	case errors.Is(err, value.Missing), errors.Is(err, sql.ErrNoRows), errors.Is(err, orders.ErrAccess):
		p = &management.Problem{Status: 404, Code: "NOT_FOUND"}
	case errors.Is(err, invalid):
		p = &management.Problem{Status: 400, Code: "INVALID_BODY"}
	case errors.Is(err, unauthorized):
		p = &management.Problem{Status: 401, Code: "UNAUTHORIZED"}
	case errors.Is(err, conflict):
		p = &management.Problem{Status: 409, Code: "CONFLICT"}
	case errors.As(err, &pg):
		switch pg.Code {
		case "23505":
			p = &management.Problem{Status: 409, Code: "CONFLICT"}
		case "23503", "23514", "22P02", "22003":
			p = &management.Problem{Status: 422, Code: "INVALID_REFERENCE"}
		}
	}
	if p == nil {
		p = &management.Problem{Status: 500, Code: "INTERNAL"}
	}
	send(w, p.Status, object{"error": object{"code": p.Code, "message": problemMessage(p.Status), "details": nil}, "request_id": w.Header().Get("X-Request-ID")})
}

func (s *Server) management(mux *http.ServeMux) {
	api := http.NewServeMux()
	actor := func(req *http.Request, _ ...string) (*request, error) {
		return req.Context().Value(actorKey{}).(*request), nil
	}
	product := func(req *http.Request) (*request, error) {
		r, _ := actor(req)
		var found bool
		err := s.DB.QueryRowContext(req.Context(), "SELECT EXISTS(SELECT FROM products WHERE shop_id=$1 AND id::text=$2)", r.scope, req.PathValue("productId")).Scan(&found)
		if err == nil && !found {
			err = problem(404, "PRODUCT_NOT_FOUND", "")
		}
		return r, err
	}
	decode := func(w http.ResponseWriter, req *http.Request, v any) bool {
		r, _ := actor(req)
		if r.read(v) != nil {
			fail(w, req, invalid)
			return false
		}
		return true
	}
	catalogAPI := management.Catalog[*request, *request]{
		HTTP: management.HTTP{Decode: decode, Fail: fail, JSON: send, Error: problem}, Read: commercepg.New(s.DB), ShopActor: actor, ProductOwner: product,
		Owner: func(r *request) string { return r.scope }, NewID: uuid, Limit: func() int { return 500 }, Images: s.images,
		Authorized: func(r *request) core.Within[*request] {
			return func(ctx context.Context, fn func(*request) error) error {
				return r.atomic(func() error {
					if r.grant == nil && !match("Bearer "+s.Config.Shops[r.shop].Key, r.Header.Get("Authorization")) {
						return unauthorized
					}
					return fn(r)
				})
			}
		},
	}
	wrap := func(op func(*request) (any, error), status int) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			r, err := actor(req)
			if req.PathValue("productId") != "" {
				r, err = product(req)
			}
			if err == nil {
				var v any
				v, err = op(r)
				if err == nil {
					if status == 204 {
						w.WriteHeader(204)
					} else {
						send(w, status, v)
					}
					return
				}
			}
			fail(w, req, err)
		}
	}
	catalogAPI.Register(api, management.Operations{
		PatchImage: wrap((*request).patchImage, 204), PrepareImageUpload: wrap((*request).prepareImage, 201), AttachImage: wrap((*request).attachImage, 201), DeleteImage: wrap((*request).deleteImage, 200),
		SellerOrders: wrap((*request).sellerOrders, 200), SellerOrder: wrap((*request).sellerOrder, 200), Fulfillment: wrap((*request).fulfill, 200),
		OpsSellerRefunds: wrap((*request).refundRequests, 200), OpsUpdateRefund: wrap((*request).updateRefund, 200), GetShipping: wrap((*request).shipping, 200), UpdateShipping: wrap((*request).shipping, 200),
		ListGateways: wrap((*request).gateways, 200), CreateGateway: wrap((*request).gateways, 201), TogglePaymentMethod: wrap((*request).gateways, 200),
	})
	mux.HandleFunc("/v1/shops/{shopId}/", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("X-Request-ID", uuid())
		shop := req.PathValue("shopId")
		cfg, ok := s.Config.Shops[shop]
		r := &request{Server: s, config: cfg, shop: shop, Request: req}
		token, external := strings.CutPrefix(req.Header.Get("Authorization"), "Dashboard ")
		limit := int64(1 << 20)
		if external && req.Method == "PUT" && strings.Contains(req.URL.Path, "/media/uploads/") {
			limit = 10000000
		}
		req.Body = http.MaxBytesReader(w, req.Body, limit)
		if !ok || (external && r.delegate(token) != nil) || (!external && !match("Bearer "+cfg.Key, req.Header.Get("Authorization"))) || (req.Header.Get("X-Shop-ID") != "" && req.Header.Get("X-Shop-ID") != shop) {
			fail(w, req, unauthorized)
			return
		}
		if err := s.DB.QueryRowContext(req.Context(), "SELECT commerce_id FROM engine.shops WHERE id=$1", shop).Scan(&r.scope); err != nil {
			fail(w, req, err)
			return
		}

		r.Request = req.WithContext(context.WithValue(req.Context(), actorKey{}, r))
		if r.extra(w) {
			return
		}
		if shop != r.scope {
			r.URL.Path = strings.Replace(r.URL.Path, "/shops/"+shop+"/", "/shops/"+r.scope+"/", 1)
			r.URL.RawPath = ""
		}
		api.ServeHTTP(w, r.Request)
	})
	mux.HandleFunc("PUT /v1/media/uploads/{uploadId}", s.uploadImage)
	mux.HandleFunc("GET /v1/media/{imageId}", s.getImage)
}

type actorKey struct{}

func (r *request) LockOwnedShop(ctx context.Context, in catalog.LockOwnedShopInput) (string, error) {
	var shop string
	err := r.tx.QueryRowContext(ctx, "SELECT commerce_id FROM shops WHERE id=$1 AND commerce_id=$2 FOR UPDATE", r.shop, in.ShopID).Scan(&shop)
	return shop, err
}
func (r *request) Audit(ctx context.Context, action, target string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var actor any
	if r.grant != nil {
		actor = r.grant.Actor
	}
	return r.exec("INSERT INTO audit_log(shop_id,action,target,data,dashboard_actor) VALUES(shop_uuid($1),$2,$3,$4,$5)", r.shop, action, target, string(raw), actor)
}
func (r *request) Changed(ctx context.Context, variant string) error {
	var active, enabled, wasLow bool
	var sid string
	var stock, threshold, episode int64
	err := r.tx.QueryRowContext(ctx, `SELECT v.status='active' AND p.status<>'archived' AND ((v.combination_key='default')=(p.variant_mode='simple')),a.enabled,a.is_low,v.stock_available,a.threshold,a.episode,a.shop_id
 FROM stock_alert_rules a JOIN product_variants v ON (a.shop_id,a.variant_id)=(v.shop_id,v.id)
 JOIN products p ON (p.shop_id,p.id)=(v.shop_id,v.product_id)
 WHERE a.variant_id=$1 AND a.shop_id=shop_uuid($2) FOR UPDATE OF a`, variant, r.shop).Scan(&active, &enabled, &wasLow, &stock, &threshold, &episode, &sid)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	low, episode := inventory.NextEpisode(active, enabled, wasLow, stock, threshold, episode)
	if low == wasLow {
		return nil
	}
	if err = r.StockAlertUpdateEpisode(ctx, commercepg.StockAlertUpdateEpisodeParams{ShopID: sid, VariantID: variant, Episode: episode, IsLow: low}); err != nil || !low {
		return err
	}
	_, err = r.StockAlertInsertEvent(ctx, commercepg.StockAlertInsertEventParams{ID: uuid(), ShopID: sid, VariantID: variant, Episode: episode, Available: stock, Threshold: threshold})
	return err
}
func (r *request) page() (int, int) {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if n < 1 {
		n = 25
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	return min(n, 100), max(0, offset)
}

type reader struct {
	commercepg.Store
	db *sql.DB
}

func (x reader) List(ctx context.Context, a orders.Scope, limit, offset int) ([]orders.Summary, error) {
	rows, e := x.db.QueryContext(ctx, `SELECT o.id,o.shop_id,s.name,o.status,o.fulfillment_status,o.shipment_hold,o.total_irr,o.created_at,o.expires_at FROM orders o JOIN shops s ON s.commerce_id=o.shop_id WHERE o.shop_id=$1 AND ($4='' OR o.buyer_user_id::text=$4) ORDER BY o.created_at DESC,o.id DESC LIMIT $2 OFFSET $3`, a.Shop, limit, offset, a.Buyer)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []orders.Summary
	for rows.Next() {
		var v orders.Summary
		if e = rows.Scan(&v.ID, &v.ShopID, &v.ShopName, &v.Status, &v.Fulfillment, &v.Hold, &v.Total, &v.Created, &v.Expires); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (x reader) Order(ctx context.Context, a orders.Scope, id string) (orders.Details, error) {
	var d orders.Details
	e := x.db.QueryRowContext(ctx, `SELECT o.id,o.shop_id,s.name,o.status,o.fulfillment_status,o.shipment_hold,o.total_irr,o.created_at,o.expires_at,o.shipping_irr,o.tracking,o.buyer_snapshot,o.quote_snapshot,o.accepted_payment_attempt_id FROM orders o JOIN shops s ON s.commerce_id=o.shop_id WHERE o.shop_id=$1 AND o.id=$2 AND ($3='' OR o.buyer_user_id::text=$3)`, a.Shop, id, a.Buyer).Scan(&d.ID, &d.ShopID, &d.ShopName, &d.Status, &d.Fulfillment, &d.Hold, &d.Total, &d.Created, &d.Expires, &d.Shipping, &d.Tracking, &d.Buyer, &d.Snapshot, &d.Accepted)
	return d, e
}
func (r *request) sellerOrders() (any, error) {
	n, o := r.page()
	rows, e := orders.List(r.Context(), reader{commercepg.New(r.DB), r.DB}, orders.Scope{Shop: r.scope}, n, o)
	return object{"orders": management.OrderList(rows)}, e
}
func (r *request) sellerOrder() (any, error) {
	d, e := orders.Get(r.Context(), reader{commercepg.New(r.DB), r.DB}, orders.Scope{Shop: r.scope, Delivery: r.grant == nil || r.grant.Delivery}, r.PathValue("orderId"), time.Now)
	if e != nil {
		return nil, e
	}
	return management.OrderDetail(d, json.RawMessage("{}"), "پرداخت در حال بررسی است"), nil
}
func (r *request) CheckTracking(context.Context, string, string, string, bool) error { return nil }
func (r *request) Delivered(context.Context, string) error                           { return nil }
func (r *request) fulfill() (any, error) {
	var b orders.Shipment
	if r.read(&b) != nil {
		return nil, invalid
	}
	err := management.Fulfill(r.Context(), r.within, r.scope, r.PathValue("orderId"), b, problem)
	if err != nil {
		return nil, err
	}
	return r.sellerOrder()
}
func (r *request) refundRequests() (any, error) {
	n, o, e := management.Page(r.Request, problem)
	if e != nil {
		return nil, e
	}
	history, e := payments.OpenHistory(r.Context(), commercepg.New(r.DB), payments.RefundScope{Actor: r.scope, Shop: r.scope, Seller: true})
	if e != nil {
		return nil, e
	}
	items, e := history.List(r.Context(), n, o)
	return object{"items": items, "next_offset": o + len(items)}, e
}
func (r *request) updateRefund() (any, error) {
	var b payments.Update
	if r.read(&b) != nil {
		return nil, invalid
	}
	return management.Refund(r.Context(), r.within, commercepg.New(r.DB), r.scope, r.scope, r.PathValue("refundId"), r.Header.Get("Idempotency-Key"), b, uuid, problem)
}
func (r *request) within(ctx context.Context, fn func(*request) error) error {
	return r.atomic(func() error { return fn(r) })
}

func problemMessage(status int) string {
	switch status {
	case 400, 422:
		return "اطلاعات درخواست معتبر نیست."
	case 401, 403:
		return "اجازهٔ دسترسی به این فروشگاه را ندارید."
	case 404:
		return "مورد درخواستی پیدا نشد."
	case 409:
		return "وضعیت فعلی با درخواست شما سازگار نیست."
	case 503:
		return "سرویس مورد نیاز در دسترس نیست."
	default:
		return "در پردازش درخواست خطایی رخ داد."
	}
}

// Both return paths lock the verified charge before reading this balance.
// Pending provider refunds reserve funds until a definite failure.
func (r *request) refundTotal(ctx context.Context, attempt string) (int64, error) {
	var used int64
	err := r.tx.QueryRowContext(ctx, `SELECT
 COALESCE((SELECT sum(amount_irr) FROM refund_outcomes WHERE payment_attempt_id=c.attempt_id),0) +
 COALESCE((SELECT sum(amount) FROM refunds f WHERE f.shop_id=c.shop_id AND f.charge=c.id AND f.status!='failed'),0)
 FROM verified_charges c WHERE c.shop_id=shop_uuid($1) AND c.attempt_id=$2`, r.shop, attempt).Scan(&used)
	return used, err
}
func (r *request) ReturnedTotal(ctx context.Context, in payments.ReturnedTotalInput) (string, error) {
	n, err := r.refundTotal(ctx, in.AttemptID)
	return strconv.FormatInt(n, 10), err
}
func (r *request) ReturnedTotalForOutcome(ctx context.Context, in payments.ReturnedTotalForOutcomeInput) (string, error) {
	return r.ReturnedTotal(ctx, payments.ReturnedTotalInput(in))
}
func (r *request) IsFullyRefunded(ctx context.Context, in orders.IsFullyRefundedInput) (bool, error) {
	var charge int64
	if err := r.tx.QueryRowContext(ctx, "SELECT amount_irr FROM verified_charges WHERE shop_id=shop_uuid($1) AND attempt_id=$2 FOR UPDATE", r.shop, in.AttemptID).Scan(&charge); err != nil {
		return false, err
	}
	used, err := r.refundTotal(ctx, in.AttemptID)
	return used >= charge, err
}
func (r *request) Deadline(ctx context.Context, id string, due time.Time) error {
	return r.enqueue("refund-deadline", id, due)
}
