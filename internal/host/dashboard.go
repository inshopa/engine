package host

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"inshopa.ir/engine/dashboard"
	"inshopa.ir/engine/internal/database"
)

// Set by the release build. An unstamped local build is not a release.
var ReleaseVersion string

func Runtime() dashboard.Runtime {
	return dashboard.Runtime{Version: ReleaseVersion, Compatibility: database.Compatibility()}
}
func DashboardCLI(ctx context.Context, db *sql.DB, args []string) error {
	if len(args) != 3 || args[1] != "--shop" || !ValidShopID(args[2]) {
		return errors.New("usage: engine dashboard pair|status|revoke --shop ID")
	}
	shop := args[2]
	switch args[0] {
	case "status":
		var state string
		err := db.QueryRowContext(ctx, "SELECT COALESCE((SELECT state FROM dashboard_links WHERE shop=$1 AND (state='active' OR (state IN ('verified','pending') AND expires_at>now())) ORDER BY state='active' DESC,expires_at DESC LIMIT 1),'disconnected')", shop).Scan(&state)
		if err == nil {
			fmt.Println(state)
		}
		return err
	case "revoke":
		_, err := db.ExecContext(ctx, "UPDATE dashboard_links SET state='revoked',verifier=NULL WHERE shop=$1", shop)
		return err
	case "pair":
		fmt.Println("Paste the signed challenge from Inshopa:")
		lines := bufio.NewScanner(os.Stdin)
		if !lines.Scan() {
			return dashboard.ErrInvalid
		}
		pub := os.Getenv("INSHOPA_DASHBOARD_PUBLIC_KEY")
		c, err := dashboard.Verify(pub, strings.TrimSpace(lines.Text()), "pair")
		if err != nil || !dashboard.ValidBase(c.Base) || c.ID == "" {
			return dashboard.ErrInvalid
		}
		fmt.Println("Built-in storefront access:", c.Builtin)
		fmt.Printf("Platform shop %s -> %s (local shop %s). Type yes to confirm: ", c.Platform, c.Base, shop)
		if !lines.Scan() || lines.Text() != "yes" {
			return errors.New("not confirmed")
		}
		code := dashboard.Random()
		_, err = db.ExecContext(ctx, `INSERT INTO dashboard_links(id,shop,platform,base,revision,issuer_key,state,verifier,expires_at,storefront)
 VALUES($1,$2,$3,$4,$5,$6,'pending',$7,$8,$9)`, c.ID, shop, c.Platform, c.Base, c.Revision, pub, dashboard.Hash([]byte(code)), time.Unix(c.Expires, 0), c.Builtin)
		if err == nil {
			fmt.Println("One-time code:", code)
		}
		return err
	default:
		return dashboard.ErrInvalid
	}
}

func (r *request) dashboardKey(label string) string {
	mac := hmac.New(sha256.New, []byte(r.config.Key))
	mac.Write([]byte(dashboard.Protocol + "/" + label))
	return dashboard.Encode(mac.Sum(nil))
}
func (s *Server) exchange(w http.ResponseWriter, req *http.Request) {
	r := &request{Server: s, Request: req}
	req.Body = http.MaxBytesReader(w, req.Body, 16384)
	var x dashboard.Exchange
	if r.read(&x) != nil {
		fail(w, req, invalid)
		return
	}
	p, e := r.prove(req.PathValue("link"), req.PathValue("kind"), x, false)
	if e != nil {
		fail(w, req, e)
		return
	}
	send(w, 200, p)
}
func (r *request) prove(link, kind string, x dashboard.Exchange, site bool) (dashboard.Proof, error) {
	var p dashboard.Proof
	var issuer, state, verifier string
	var valid, builtin bool
	var m dashboard.Manifest
	ctx := r.Context()
	tx, e := r.DB.BeginTx(ctx, nil)
	if e != nil {
		return p, e
	}
	defer tx.Rollback()
	e = tx.QueryRowContext(ctx, `SELECT l.id,l.base,l.platform,l.shop,l.revision,l.issuer_key,l.state,coalesce(l.verifier,''),l.expires_at>now() AND l.attempts<5,s.name,s.commerce_id,i.id,l.storefront FROM dashboard_links l JOIN shops s ON s.id=l.shop CROSS JOIN dashboard_instance i WHERE l.id=$1 FOR UPDATE OF l`, link).Scan(&m.ID, &m.Base, &m.Platform, &m.Shop, &m.Revision, &issuer, &state, &verifier, &valid, &m.Name, &m.CommerceID, &m.Instance, &builtin)
	if e != nil || state == "revoked" || site != (kind == "site") || site && r.shop != m.Shop {
		return p, unauthorized
	}
	c, e := dashboard.Verify(issuer, x.Token, kind)
	if e != nil || c.ID != m.ID || c.Platform != m.Platform || c.Revision != m.Revision || c.Base != m.Base || kind != "verify" && c.Shop != m.Shop {
		return p, unauthorized
	}
	cfg, ok := r.Config.Shops[m.Shop]
	if !ok {
		return p, unauthorized
	}
	r.shop, r.config = m.Shop, cfg
	if builtin {
		if site {
			return p, unauthorized
		}
		m.BuyerVersion = dashboard.BuyerVersion
		m.BuyerAuth = cfg.buyerMode()
		m.BuyerProvider = cfg.buyerProvider()
		m.BuyerMedia = r.storage != nil
		m.BuyerReturns = true
		if m.BuyerAuth == "built-in" && cfg.Google.ClientID != "" && cfg.Google.ClientSecret != "" {
			m.GoogleCallback = cfg.Google.RedirectURI
		}
		if m.BuyerAuth == "" && kind != "revoke" {
			return p, invalid
		}
	}
	switch kind {
	case "verify":
		if state != "pending" || !valid {
			return p, unauthorized
		}
		if !match(verifier, dashboard.Hash([]byte(x.Code))) {
			if _, e = tx.ExecContext(ctx, "UPDATE dashboard_links SET attempts=attempts+1 WHERE id=$1", link); e == nil {
				e = tx.Commit()
			}
			return p, unauthorized
		}
		_, e = tx.ExecContext(ctx, "UPDATE dashboard_links SET state='verified',verifier=NULL WHERE id=$1", link)
	case "site", "probe", "activate":
		if kind == "probe" {
			if !builtin || state != "active" && !(state == "verified" && valid) {
				return p, unauthorized
			}
			if m.BuyerAuth == "custom" {
				var out struct{ State string }
				provider := Gateway{Endpoint: cfg.BuyerEndpoint, Secret: cfg.BuyerSecret}
				if c.Host == "" || provider.exchange(ctx, object{"action": "probe", "shop": m.Shop, "state": c.Nonce, "callback": "https://" + c.Host + "/auth/engine/callback"}, &out) != nil || out.State != c.Nonce {
					return p, invalid
				}
			}

			var count int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM products WHERE shop_id=$1 AND status='published'", m.CommerceID).Scan(&count); err != nil {
				return p, err
			}
		}
		if state != "active" && !(state == "verified" && valid) {
			return p, unauthorized
		}
		if kind == "activate" && state != "active" {
			// Serialize replacement with checkouts holding a shared binding lock.
			var busy bool
			if _, err := tx.ExecContext(ctx, "SELECT id FROM dashboard_links WHERE shop=$1 AND storefront AND state='active' FOR UPDATE", m.Shop); err != nil {
				return p, err
			}
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE shop_id=$1 AND status IN ('pending','resolution')) AND EXISTS (SELECT 1 FROM dashboard_links WHERE shop=$2 AND storefront AND state='active')`, m.CommerceID, m.Shop).Scan(&busy); err != nil {
				return p, err
			}
			if busy {
				return p, conflict
			}
			_, e = tx.ExecContext(ctx, "UPDATE dashboard_links SET state='revoked' WHERE shop=$1 AND platform=$2 AND revision<$3 AND state='active'", m.Shop, m.Platform, m.Revision)
			if e == nil {
				_, e = tx.ExecContext(ctx, "UPDATE dashboard_links SET state='active' WHERE id=$1", link)
			}
		}
	case "status":
		if state != "active" {
			return p, unauthorized
		}
	case "revoke":
		_, e = tx.ExecContext(ctx, "UPDATE dashboard_links SET state='revoked',verifier=NULL WHERE id=$1", link)
	default:
		return p, unauthorized
	}
	if e != nil {
		return p, e
	}
	if builtin && kind != "revoke" {
		r.tx = tx
		r.scope = m.CommerceID
		ready, err := r.readiness()
		if err != nil {
			return p, err
		}
		m.Ready = &ready
	}
	key := dashboard.Private(r.dashboardKey("proof"))
	m.PublicKey = dashboard.Public(key)
	m.Version = dashboard.Protocol
	runtime := Runtime()
	m.Runtime = &runtime
	m.Management = dashboard.ManagementVersion
	m.MaxImages = cfg.Limits.Images
	m.MaxImageBytes = dashboard.MaxImageBytes
	m.Images = r.storage != nil
	m.Operations = slices.Clone(dashboard.Operations)
	slices.Sort(m.Operations)
	m.Gateways = []string{}
	for k := range cfg.Gateways {
		m.Gateways = append(m.Gateways, k)
		if cfg.Gateways[k].Sandbox {
			m.Sandbox = append(m.Sandbox, k)
		}
	}
	slices.Sort(m.Gateways)
	slices.Sort(m.Sandbox)
	p.Manifest = m
	p.Signature = dashboard.Sign(key, dashboard.Claims{Kind: "proof", Binding: m.Binding, Nonce: c.Nonce, Operation: kind, Body: dashboard.Fingerprint(m)}, time.Minute)
	return p, tx.Commit()
}

func (r *request) delegate(token string) error {
	var b dashboard.Binding
	var pub string
	ctx := r.Context()
	e := r.DB.QueryRowContext(ctx, "SELECT id,base,platform,shop,revision,issuer_key FROM dashboard_links WHERE shop=$1 AND state='active'", r.shop).Scan(&b.ID, &b.Base, &b.Platform, &b.Shop, &b.Revision, &pub)
	if e != nil {
		return unauthorized
	}
	c, e := dashboard.Verify(pub, token, "request")
	suffix := strings.TrimPrefix(r.URL.RequestURI(), "/v1/shops/"+r.shop)
	op := dashboard.Operation(r.Method, suffix)
	if e != nil || c.Binding != b || op == "" || op != c.Operation || c.Method != r.Method || c.Target != suffix || c.Actor == "" || c.Idempotency != r.Header.Get("Idempotency-Key") || c.Expires > time.Now().Unix()+31 {
		return unauthorized
	}
	if (op == "createGatewayVersion" || op == "toggleShopPaymentMethod" || op == "updateSellerRefund") && !c.Fresh {
		return unauthorized
	}
	raw, e := io.ReadAll(r.Body)
	if e != nil || dashboard.Hash(raw) != c.Body {
		return unauthorized
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	_, e = r.DB.ExecContext(ctx, `WITH expired AS (DELETE FROM dashboard_requests WHERE expires_at<now()) INSERT INTO dashboard_requests(nonce,link,actor,operation,expires_at) VALUES($1,$2,$3,$4,$5)`, c.Nonce, c.ID, c.Actor, c.Operation, time.Unix(c.Expires, 0))
	if e != nil {
		return unauthorized
	}
	r.grant = &c
	return nil
}
func (r *request) checkUpload(id string) error {
	if r.grant == nil {
		return nil
	}
	var ok bool
	if r.DB.QueryRowContext(r.Context(), "SELECT true FROM dashboard_uploads WHERE upload_id=$1 AND actor=$2 AND link=$3 AND expires_at>now()", id, r.grant.Actor, r.grant.ID).Scan(&ok) != nil {
		return unauthorized
	}
	return nil
}
func (r *request) extra(w http.ResponseWriter) bool {
	if r.grant == nil {
		return false
	}
	switch r.grant.Operation {
	case "usage":
		var n, size int64
		if e := r.DB.QueryRowContext(r.Context(), "SELECT (SELECT count(*) FROM products WHERE shop_id=$1),"+storageUsage, r.scope).Scan(&n, &size); e != nil {
			fail(w, r.Request, e)
		} else {
			ready, err := r.readiness()
			if err != nil {
				fail(w, r.Request, err)
				return true
			}
			send(w, 200, object{"products": n, "storage_bytes": size, "max_products": r.config.Limits.Products, "max_images": r.config.Limits.Images, "max_storage_bytes": r.config.Limits.Storage, "ready": ready})
		}
	case "overview":
		r.overview(w)
	case "upload":
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if e := r.checkUpload(id); e != nil {
			fail(w, r.Request, e)
			return true
		}
		r.SetPathValue("uploadId", id)
		r.Header.Set("X-Upload-Token", r.dashboardKey("upload/"+id))
		r.uploadImage(w, r.Request)
	case "image":
		r.SetPathValue("imageId", r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		r.Header.Set("X-Shop-ID", r.shop)
		r.getImage(w, r.Request)
	default:
		return false
	}
	return true
}
