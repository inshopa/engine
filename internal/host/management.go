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
	"inshopa.ir/engine/core/events"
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
	catalogAPI := management.Catalog[*request, *request]{
		HTTP: management.SellerHTTP(management.HTTP{Fail: fail, JSON: send, Error: problem}), Read: commercepg.New(s.DB), ShopActor: actor, ProductOwner: product,
		Owner: func(r *request) string { return r.scope }, NewID: uuid, Limit: func(r *request) int { return r.config.Limits.Products }, Images: s.images,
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
	catalogAPI.Register(api)
	principal := func(req *http.Request) (*request, error) { return actor(req) }
	panel := management.Panel[*request, *request, management.GatewayInput, reader]{
		HTTP: catalogAPI.HTTP, Read: commercepg.New(s.DB), NewID: uuid,
		Scope:       func(r *request, _ *http.Request) string { return r.scope },
		Orders:      func(req *http.Request, _ bool) (*request, error) { return actor(req) },
		OrderReader: func(*request) reader { return reader{commercepg.New(s.DB), s.DB} },
		Delivery:    func(r *request) bool { return r.grant == nil || r.grant.Delivery },
		Detail: func(_ *http.Request, _ reader, d orders.Details) map[string]any {
			return management.OrderDetail(d, json.RawMessage("{}"), "پرداخت در حال بررسی است")
		},
		Within:  catalogAPI.Authorized,
		Refunds: principal, Actor: func(r *request) string { return r.scope },
		RefundTx: func(r *request, _ string) core.Within[*request] { return catalogAPI.Authorized(r) },
		Shipping: principal, City: (*request).City, LockShipping: (*request).lockShipping,
		Images:   management.ImageHost[*request]{Owner: product, Ready: func(r *request) bool { return r.storage != nil }, Lifetime: 15 * time.Minute, Token: (*request).uploadToken, Check: (*request).checkUpload, Lock: (*request).imageTx},
		Gateways: management.GatewayHost[*request, management.GatewayInput]{Authorize: principal, List: (*request).listGateways, Create: (*request).createGateway, Toggle: (*request).toggleGateway},
	}
	panel.Register(api)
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
	return inventory.Evaluate(ctx, r.Store, inventory.Rule{Shop: sid, Variant: variant, Active: active, Enabled: enabled, Low: wasLow, Available: stock, Threshold: threshold, Episode: episode}, uuid, func(event string, _ time.Time) error {
		return r.record(ctx, sid, events.Low, variant, event)
	})
}

type reader struct {
	commercepg.Store
	db *sql.DB
}

func (x reader) name(ctx context.Context, shop string) (string, error) {
	var name string
	err := x.db.QueryRowContext(ctx, "SELECT name FROM shops WHERE commerce_id=$1", shop).Scan(&name)
	return name, err
}
func (x reader) List(ctx context.Context, a orders.Scope, limit, offset int) ([]orders.Summary, error) {
	if a.Shop == "" {
		return nil, orders.ErrAccess
	}
	rows, err := x.Store.List(ctx, a, limit, offset)
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	name, err := x.name(ctx, a.Shop)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].ShopName = name
	}
	return rows, nil
}
func (x reader) Order(ctx context.Context, a orders.Scope, id string) (orders.Details, error) {
	if a.Shop == "" {
		return orders.Details{}, orders.ErrAccess
	}
	d, err := x.Store.Order(ctx, a, id)
	if err == nil {
		d.ShopName, err = x.name(ctx, a.Shop)
	}
	return d, err
}
func (r *request) CheckTracking(context.Context, string, string, string, bool) error { return nil }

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
 COALESCE((SELECT sum(amount_irr) FROM settled_refunds WHERE payment_attempt_id=c.attempt_id),0) +
 COALESCE((SELECT sum(amount) FROM refunds f WHERE f.shop_id=c.shop_id AND f.charge=c.id AND f.status IN ('new','unknown','manual')),0)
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
func (r *request) Deadline(ctx context.Context, shop, id string, due time.Time) error {
	if shop != r.scope {
		return unauthorized
	}
	return r.enqueue("refund-deadline", id, due)
}
