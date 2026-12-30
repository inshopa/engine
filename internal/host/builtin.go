package host

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"inshopa.ir/engine/dashboard"
)

func (s Shop) buyerProvider() string {
	if s.BuyerAuth == "custom" {
		return dashboard.Hash([]byte(s.BuyerEndpoint))
	}
	return ""
}

func (s Shop) buyerMode() string {
	switch s.BuyerAuth {
	case "", "managed":
		return "managed"
	case "built-in":
		if _, err := s.sms(); err == nil {
			return "built-in"
		}
	case "custom":
		if dashboard.ValidBase(s.BuyerEndpoint) && len(s.BuyerSecret) >= 32 && s.BuyerSecret != s.Key && s.BuyerSecret != s.StorefrontKey {
			return "custom"
		}
	}
	return ""
}
func (r *request) linkID() string {
	if r.buyerGrant == nil {
		return ""
	}
	return r.buyerGrant.ID
}
func (r *request) buyerHost() string {
	if r.buyerGrant == nil {
		return ""
	}
	return r.buyerGrant.Host
}

func (r *request) authorizeBuyer(token string) error {
	var b dashboard.Binding
	var pub, instance string
	ctx := r.Context()
	err := r.DB.QueryRowContext(ctx, `SELECT l.id,l.base,l.platform,l.shop,l.revision,l.issuer_key,i.id
 FROM dashboard_links l CROSS JOIN dashboard_instance i WHERE l.shop=$1 AND l.state='active' AND l.storefront`, r.shop).Scan(&b.ID, &b.Base, &b.Platform, &b.Shop, &b.Revision, &pub, &instance)
	if err != nil {
		return unauthorized
	}
	c, e := dashboard.Verify(pub, token, "storefront")
	target := strings.TrimPrefix(r.URL.RequestURI(), "/v1")
	op := dashboard.BuyerOperation(r.Method, target)
	if e != nil || c.Binding != b || c.Instance != instance || c.CommerceID != r.scope || c.Host == "" || c.PaymentHost == "" || c.BuyerAuth == "" || c.BuyerAuth != r.config.buyerMode() || c.BuyerProvider != r.config.buyerProvider() || !dashboard.BuyerAuthAllowed(c.BuyerAuth, op) || op == "" || c.Operation != op || c.Method != r.Method || c.Target != target || c.Idempotency != r.Header.Get("Idempotency-Key") || c.Expires > time.Now().Unix()+31 || dashboard.PaymentOperation(op) && c.Host != c.PaymentHost || c.Session != dashboard.Hash([]byte(r.Header.Get("X-Session-Token"))) {
		return unauthorized
	}
	raw, e := io.ReadAll(r.Body)
	if e != nil || dashboard.Hash(raw) != c.Body {
		return unauthorized
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var nonce string
	err = r.DB.QueryRowContext(ctx, `WITH expired AS (DELETE FROM dashboard_requests WHERE expires_at<now()) INSERT INTO dashboard_requests(nonce,link,actor,operation,expires_at) SELECT $1,id,'storefront',$3,$4 FROM dashboard_links WHERE id=$2 AND state='active' AND storefront RETURNING nonce`, c.Nonce, c.ID, op, time.Unix(c.Expires, 0)).Scan(&nonce)
	if err != nil {
		return unauthorized
	}
	r.buyerGrant = &c
	return nil
}

func (r *request) buyerExtra(w http.ResponseWriter) bool {
	g := r.buyerGrant
	switch g.Operation {
	case "image":
		r.SetPathValue("imageId", r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		r.getImage(w, r.Request)
	case "sitemap":
		rows, err := r.DB.QueryContext(r.Context(), `SELECT p.id,coalesce(json_agg(i.id ORDER BY i.position,i.id) FILTER(WHERE i.id IS NOT NULL),'[]') FROM products p LEFT JOIN product_images i ON i.shop_id=p.shop_id AND i.product_id=p.id WHERE p.shop_id=$1 AND p.status='published' GROUP BY p.id ORDER BY p.id`, r.scope)
		if err != nil {
			fail(w, r.Request, err)
			return true
		}
		defer rows.Close()
		items := []object{}
		for rows.Next() {
			var key string
			var images json.RawMessage
			if err := rows.Scan(&key, &images); err != nil {
				fail(w, r.Request, err)
				return true
			}
			items = append(items, object{"id": key, "images": images})
		}
		if err = rows.Err(); err != nil {
			fail(w, r.Request, err)
			return true
		}
		send(w, 200, items)
	case "return":
		parts := strings.Split(r.URL.Path, "/")
		if parts[len(parts)-2] != g.ID {
			fail(w, r.Request, unauthorized)
			return true
		}
		// Only the signed envelope carries the bank fields. Never include these in the routing lookup.
		var callback struct{ Method, Form string }
		if r.read(&callback) != nil || (callback.Method != "GET" && callback.Method != "POST") || len(callback.Form) > 16384 {
			fail(w, r.Request, invalid)
			return true
		}
		r.Method = callback.Method
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Body = io.NopCloser(strings.NewReader(callback.Form))
		r.ContentLength = int64(len(callback.Form))
		if r.Method == "GET" {
			r.URL.RawQuery = callback.Form
		}
		r.SetPathValue("shop", r.shop)
		r.SetPathValue("id", parts[len(parts)-1])
		r.callback(w, r.Request)
	default:
		if !strings.HasPrefix(g.Operation, "auth/") {
			return false
		}
		r.Header.Set("X-Session", r.Header.Get("X-Session-Token"))
		if g.Operation == "auth/logout" {
			r.Body = io.NopCloser(strings.NewReader("{}"))
		}
		v, err := r.builtinAuth(strings.TrimPrefix(g.Operation, "auth/"))
		if err != nil {
			fail(w, r.Request, err)
		} else {
			send(w, 200, v)
		}
	}
	return true
}

func (r *request) builtinAuth(action string) (any, error) {
	g := r.buyerGrant
	var identity claims
	switch action {
	case "exchange":
		if g.Actor == "" || g.Phone == "" {
			return nil, unauthorized
		}
		identity = claims{"inshopa-builtin", g.Actor, normalize(g.Phone), true}
	case "custom", "custom-return":
		var in struct{ State, Code string }
		if r.read(&in) != nil {
			return nil, invalid
		}
		ctx := r.Context()
		key := g.ID + "/" + g.Host + "/"
		if action == "custom" {
			in.State = dashboard.Random()
			in.Code = ""
		} else {
			var consumed string
			if len(in.Code) == 0 || len(in.Code) > 512 || r.DB.QueryRowContext(ctx, "DELETE FROM challenges WHERE shop=$1 AND id=$2 AND kind='custom' AND expires>now() RETURNING id", r.shop, digest(key+in.State)).Scan(&consumed) != nil {
				return nil, unauthorized
			}
		}
		var out struct {
			URL, Subject, Phone string
			Verified            bool
		}
		provider := Gateway{Endpoint: r.config.BuyerEndpoint, Secret: r.config.BuyerSecret}
		if err := provider.exchange(ctx, object{"shop": r.shop, "action": action, "callback": "https://" + g.Host + "/auth/engine/callback", "state": in.State, "code": in.Code}, &out); err != nil {
			return nil, err
		}
		if action == "custom" {
			if !trusted(out.URL) || !strings.HasPrefix(out.URL, "https://") {
				return nil, invalid
			}
			_, err := r.DB.ExecContext(ctx, "INSERT INTO challenges(shop,id,kind,digest,payload,expires) VALUES($1,$2,'custom',$2,'{}',now()+interval '5 minutes')", r.shop, digest(key+in.State))
			return object{"state": in.State, "url": out.URL}, err
		}
		if !out.Verified {
			return nil, unauthorized
		}
		identity = claims{"customer-builtin", out.Subject, normalize(out.Phone), true}
	default:
		if strings.HasPrefix(action, "google") && r.config.Google.RedirectURI != "https://"+g.Host+"/auth/engine/callback" {
			return nil, invalid
		}
		return r.auth(action)
	}
	buyer, err := r.link(identity, "")
	if err != nil {
		return nil, err
	}
	return r.issue(buyer)
}
