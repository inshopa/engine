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
		Offer: func(req *http.Request, shop string, total int64) *snapppay.Offer {
			r := buyerRequest(req)
			if r.scope != shop {
				return nil
			}
			methods, err := r.paymentMethods()
			if err != nil {
				return nil
			}
			for _, m := range methods {
				if m.Provider == "snapppay" {
					return r.snappOffer(total)
				}
			}
			return nil
		},
		Changed: func(v any) error { return &changedQuote{v} },
		Payment: func(w http.ResponseWriter, req *http.Request, buyer orders.Buyer, order, attempt string) {
			buyerRequest(req).paymentInfo(w, buyer, order, attempt)
		},
		Refresh: func(req *http.Request, b orders.Buyer) error {
			r := buyerRequest(req)
			if r.scope == "" {
				return unauthorized
			}
			rows, err := commercepg.New(s.DB).BuyerRefreshAttempts(req.Context(), r.scope, b.UserID, req.PathValue("orderId"), r.paymentOrigin())
			if err != nil {
				return err
			}
			// Only process can claim a due job, including jobs carrying saved callback evidence.
			for _, a := range rows {
				attempt := *r
				attempt.process("payment", a.ID)
			}
			return nil
		},
		Orders: func() reader { return reader{commercepg.New(s.DB), s.DB} },
		Detail: func(req *http.Request, _ reader, d orders.Details) object {
			out := management.OrderDetail(d, json.RawMessage("{}"), "پرداخت در حال بررسی است")
			if d.Retry {
				r := buyerRequest(req)
				if methods, e := r.paymentMethods(); e == nil {
					names, offer := reconcile.RetryMethods(methods, d.Total, func(reconcile.Method) *snapppay.Offer { return r.snappOffer(d.Total) })
					out["retry_methods"] = names
					if offer != nil {
						out["snapppay_offer"] = offer
					}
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

func (r *request) snappOffer(total int64) *snapppay.Offer {
	g := r.config.Gateways["snapppay"]
	if g.Endpoint != "" {
		return nil
	}
	return reconcile.Offer(r.Context(), snapppay.Client{Transport: r.paymentTransport}, g.snappBase(), g.Snapp, total)
}
func (r *request) methods() ([]string, error) {
	methods, err := r.paymentMethods()
	names := make([]string, len(methods))
	for i, m := range methods {
		names[i] = m.Provider
	}
	return names, err
}
func (r *request) paymentMethods() ([]reconcile.Method, error) {
	var db interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	} = r.DB
	if r.tx != nil {
		db = r.tx
	}
	rows, err := db.QueryContext(r.Context(), "SELECT provider,fingerprint,mode FROM gateway_settings WHERE shop_id=$1 AND current AND enabled ORDER BY provider", r.scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	methods := []reconcile.Method{}
	for rows.Next() {
		var name, fingerprint, mode string
		if err = rows.Scan(&name, &fingerprint, &mode); err != nil {
			return nil, err
		}
		if g, ok := r.config.Gateways[name]; ok && g.fingerprint() == fingerprint && mode == g.mode(name) {
			methods = append(methods, reconcile.Method{Provider: name, Mode: mode})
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
	return orders.Assess(setup.ProductsReady, setup.ShippingReady, setup.Province, setup.City, r.City, v.Methods), err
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

func (r *request) paymentInfo(w http.ResponseWriter, buyer orders.Buyer, order, attempt string) {
	r.process("payment", attempt)
	v, err := commercepg.New(r.DB).Checkout(r.Context(), r.scope, buyer.UserID, order, attempt)
	if err != nil {
		fail(w, r.Request, err)
		return
	}
	status, mode, ref, target := v.Status, v.ProviderMode, v.ProviderReference.String, v.RedirectUrl.String
	out := object{"order_id": order, "attempt_id": attempt, "provider": v.Provider, "provider_mode": mode, "payment_status": status, "expires_at": v.ExpiresAt}
	if v.Payable && (mode == "custom" || mode == "custom_sandbox") {
		var raw []byte
		err = r.DB.QueryRowContext(r.Context(), `SELECT jsonb_strip_nulls(jsonb_build_object('payment_url',a.details->'url','payment_form',a.details->'form')) FROM payment_attempts a JOIN orders o ON (o.shop_id,o.id)=(a.shop_id,a.order_id) WHERE a.shop_id=$1 AND a.id=$2 AND o.id=$3 AND o.buyer_user_id=$4 AND o.status='pending' AND o.expires_at>now() AND a.status='pending'`, r.scope, attempt, order, buyer.UserID).Scan(&raw)
		if err != nil && err != sql.ErrNoRows {
			fail(w, r.Request, err)
			return
		}
		if err == nil {
			if err = json.Unmarshal(raw, &out); err != nil {
				fail(w, r.Request, err)
				return
			}
		}
	} else if v.Payable {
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
