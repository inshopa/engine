package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"inshopa.ir/engine/providers/reconcile"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/core/value"
	"inshopa.ir/engine/dashboard"
	"inshopa.ir/engine/management"
	"inshopa.ir/engine/providers/snapppay"
	"inshopa.ir/engine/storefront"
)

func buyerRequest(req *http.Request) *request { return req.Context().Value(actorKey{}).(*request) }

func (s *Server) storefront(m *http.ServeMux) {
	api := http.NewServeMux()
	routes := storefront.API[*request, reader]{
		HTTP: management.HTTP{Decode: func(w http.ResponseWriter, req *http.Request, v any) bool {
			if buyerRequest(req).read(v) != nil {
				fail(w, req, invalid)
				return false
			}
			return true
		}, JSON: send, Fail: func(w http.ResponseWriter, req *http.Request, e error) {
			if q, ok := e.(*changedQuote); ok {
				send(w, 409, object{"error": object{"code": "CHECKOUT_CHANGED", "message": "اطلاعات سفارش تغییر کرده است.", "details": object{"quote": q.quote}}, "request_id": w.Header().Get("X-Request-ID")})
				return
			}
			fail(w, req, e)
		}, Error: problem},
		Read: commercepg.New(s.DB), Images: s.images, NewID: uuid,
		Resolve:      func(req *http.Request) (string, error) { return buyerRequest(req).scope, nil },
		Authenticate: func(req *http.Request) (storefront.Actor[*request], error) { return buyerRequest(req).actor() },
		Prepare:      func(r *request, _ string) *request { return r },
		Offer:        func(*http.Request, string, int64) *snapppay.Offer { return nil },
		Changed:      func(v any) error { return &changedQuote{v} },
		Payment: func(w http.ResponseWriter, req *http.Request, order, attempt string) {
			buyerRequest(req).paymentInfo(w, order, attempt)
		},
		Refresh: func(req *http.Request, b orders.Buyer) error {
			r := buyerRequest(req)
			aid, err := commercepg.New(s.DB).BuyerRefreshAttempt(req.Context(), r.scope, b.UserID, req.PathValue("orderId"))
			if err == value.Missing {
				return nil
			}
			if err != nil {
				return err
			}
			r.process("payment", aid)
			return nil
		},
		Orders: func() reader { return reader{commercepg.New(s.DB), s.DB} },
		Detail: func(req *http.Request, _ reader, d orders.Details) object {
			out := management.OrderDetail(d, json.RawMessage("{}"), "پرداخت در حال بررسی است")
			if d.Retry {
				if methods, e := buyerRequest(req).methods(); e == nil {
					available := methods[:0]
					for _, method := range methods {
						if buyerRequest(req).acceptsAmount(method, d.Total) {
							available = append(available, method)
						}
					}
					out["retry_methods"] = available
				}
			}
			return out
		},
	}
	routes.Register(api, storeInfo, locations)
	handle := func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("X-Request-ID", uuid())
		shop := req.Header.Get("X-Shop-ID")
		cfg, ok := s.Config.Shops[shop]
		token, delegated := strings.CutPrefix(req.Header.Get("Authorization"), "Storefront ")
		if !ok || !delegated && (cfg.StorefrontKey == "" || !match("Bearer "+cfg.StorefrontKey, req.Header.Get("Authorization"))) {
			fail(w, req, unauthorized)
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 1<<20)
		r := &request{Server: s, Request: req, shop: shop, config: cfg}
		if e := s.DB.QueryRowContext(req.Context(), "SELECT commerce_id FROM shops WHERE id=$1", shop).Scan(&r.scope); e != nil {
			fail(w, req, e)
			return
		}
		r.Request = req.WithContext(context.WithValue(req.Context(), actorKey{}, r))
		if delegated {
			if err := r.authorizeBuyer(token); err != nil {
				fail(w, req, err)
				return
			}
			if r.buyerExtra(w) {
				return
			}
		}
		api.ServeHTTP(w, r.Request)
	}
	for _, path := range []string{"GET /v1/storefront", "GET /v1/storefront/", "POST /v1/storefront/auth/{action}", "POST /v1/storefront/return/{link}/{id}", "GET /v1/locations", "/v1/me/"} {
		m.HandleFunc(path, handle)
	}
}

type changedQuote struct{ quote any }

func (*changedQuote) Error() string { return "CHECKOUT_CHANGED" }

func (r *request) actor() (storefront.Actor[*request], error) {
	var a storefront.Actor[*request]
	token := r.Header.Get("X-Session-Token")
	session, err := r.lookupBuyer(r.Context(), token, nil)
	if err != nil {
		return a, err
	}
	a.UserID, a.PhoneVerified = session.commerceID, session.verified
	r.commerceBuyer = a.UserID
	a.ShopID = r.scope
	u, _ := url.Parse(r.Config.PublicURL)
	a.Host = u.Host
	if r.buyerGrant != nil {
		a.Host = r.buyerHost()
	}
	a.Within = func(ctx context.Context, fn func(*request) error) error {
		return r.atomic(func() error {
			if err := r.confirmBuyer(ctx, token, session); err != nil {
				return err
			}
			return fn(r)
		})
	}
	return a, nil
}

func (r *request) methods() ([]string, error) {
	var db interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	} = r.DB
	if r.tx != nil {
		db = r.tx
	}
	rows, err := db.QueryContext(r.Context(), "SELECT provider,fingerprint FROM gateway_settings WHERE shop_id=$1 AND current AND enabled ORDER BY provider", r.scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	methods := []string{}
	for rows.Next() {
		var name, fingerprint string
		if err = rows.Scan(&name, &fingerprint); err != nil {
			return nil, err
		}
		if g, ok := r.config.Gateways[name]; ok && g.fingerprint() == fingerprint {
			methods = append(methods, name)
		}
	}
	return methods, rows.Err()
}

func (r *request) readiness() (v dashboard.Readiness, err error) {
	v.Methods, err = r.methods()
	if err != nil {
		return
	}
	store := commercepg.New(r.DB)
	if r.tx != nil {
		store = commercepg.New(r.tx)
	}
	setup, err := store.ShopSetup(r.Context(), r.scope)
	v.Products = setup.ProductsReady
	v.Shipping = setup.ShippingReady && len(r.config.Cities) > 0
	return
}
func storeInfo(w http.ResponseWriter, req *http.Request) {
	r := buyerRequest(req)
	var name string
	if e := r.DB.QueryRowContext(req.Context(), "SELECT name FROM shops WHERE id=$1", r.shop).Scan(&name); e != nil {
		fail(w, req, e)
		return
	}
	ready, e := r.readiness()
	if e != nil {
		fail(w, req, e)
		return
	}
	send(w, 200, object{"description": "", "seo_title": "", "seo_description": "", "enamad": object{}, "id": r.scope, "name": name, "slug": r.shop, "status": "active", "payment_methods": ready.Methods, "purchasing_available": ready.Ready()})
}

func locations(w http.ResponseWriter, req *http.Request) {
	places := buyerRequest(req).config.Cities
	ids := make([]string, 0, len(places))
	for id := range places {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	provinces := []object{}
	for _, id := range ids {
		cities := []object{}
		for _, city := range places[id] {
			cities = append(cities, object{"id": city, "name": city})
		}
		provinces = append(provinces, object{"id": id, "name": id, "cities": cities})
	}
	send(w, 200, object{"local_test_fixture": false, "provinces": provinces})
}

func (r *request) paymentInfo(w http.ResponseWriter, order, attempt string) {
	r.process("payment", attempt)
	var raw []byte
	var status, ref, target string
	var payable bool
	err := r.DB.QueryRowContext(r.Context(), `SELECT a.status,coalesce(a.provider_reference,''),coalesce(a.redirect_url,''),o.status='pending' AND a.status='pending' AND o.expires_at>now(),jsonb_strip_nulls(jsonb_build_object('order_id',o.id,'attempt_id',a.id,'provider',a.provider,'provider_mode',a.provider_mode,'payment_status',a.status,'expires_at',o.expires_at,
 'payment_url',CASE WHEN o.status='pending' AND a.status='pending' AND o.expires_at>now() THEN a.details->'url' END,
 'payment_form',CASE WHEN o.status='pending' AND a.status='pending' AND o.expires_at>now() THEN a.details->'form' END))
 FROM payment_attempts a JOIN orders o ON (o.shop_id,o.id)=(a.shop_id,a.order_id)
 WHERE a.shop_id=$1 AND a.id=$2 AND a.order_id=$3 AND o.buyer_user_id=$4`, r.scope, attempt, order, r.commerceBuyer).Scan(&status, &ref, &target, &payable, &raw)
	if err != nil {
		fail(w, r.Request, err)
		return
	}
	var out object
	if e := json.Unmarshal(raw, &out); e != nil {
		fail(w, r.Request, e)
		return
	}
	mode, _ := out["provider_mode"].(string)
	if payable && mode != "custom" && mode != "custom_sandbox" {
		delete(out, "payment_url")
		delete(out, "payment_form")
		if mode == "pasargad" {
			if _, _, err := r.load(attempt); err != nil {
				fail(w, r.Request, err)
				return
			}
		}
		dest, form := reconcile.Redirect(mode, ref, target, r.config.Gateways["pasargad"].Dorsa)
		if dest != "" {
			out["payment_url"] = dest
		}
		if form != nil {
			out["payment_form"] = form
		}
	}
	out["message"] = "پرداخت در حال بررسی است."
	out["mock"] = out["provider_mode"] == "mock"
	if _, ok := out["payment_url"]; !ok {
		out["payment_url"] = nil
	}
	code := 200
	switch status {
	case "unknown", "initiating":
		code = 202
		delete(out, "mock")
		delete(out, "expires_at")
		delete(out, "payment_url")
		out["payment_status"] = "unknown"
	case "failed":
		out["message"] = "پرداخت ناموفق بود."
	case "verified":
		out["message"] = "نتیجه پرداخت ثبت شد."
	}
	send(w, code, out)
}
