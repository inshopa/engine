package host

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"math/big"
	"regexp"
	"strings"
)

var mobile = regexp.MustCompile("^\\+989[0-9]{9}$")

func normalize(phone string) string {
	if strings.HasPrefix(phone, "09") {
		return "+98" + phone[1:]
	}
	return phone
}
func mac(key, msg string) string {
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(msg))
	return hex.EncodeToString(h.Sum(nil))
}

type claims struct {
	Issuer, Subject, Phone string
	Verified               bool
}

func (r *request) link(c claims, active string) (string, error) {
	var buyer string
	ctx := r.Context()
	if c.Issuer == "" || c.Subject == "" || len(c.Subject) > 255 || c.Verified && !mobile.MatchString(c.Phone) {
		return "", invalid
	}
	err := r.atomic(func() error {
		e := r.tx.QueryRowContext(ctx, "SELECT buyer FROM engine.identities WHERE shop=$1 AND issuer=$2 AND subject=$3 FOR UPDATE", r.shop, c.Issuer, c.Subject).Scan(&buyer)
		if e == nil {
			if active != "" && active != buyer {
				return conflict
			}
			if c.Verified {
				return r.exec("UPDATE engine.buyers SET phone=$3,verified=true WHERE shop=$1 AND id=$2 AND (phone IS NULL OR phone=$3)", r.shop, buyer, c.Phone)
			}
			return nil
		}
		if e != sql.ErrNoRows {
			return e
		}
		buyer = active
		if buyer == "" {
			buyer = id()
			if c.Verified {
				// A proven phone can attach a second login method to its existing account.
				e = r.tx.QueryRowContext(ctx, `INSERT INTO engine.buyers(shop,id,phone,verified) VALUES ($1,$2,$3,true)
 ON CONFLICT(shop,phone) DO UPDATE SET verified=true RETURNING id`, r.shop, buyer, c.Phone).Scan(&buyer)
			} else {
				e = r.exec("INSERT INTO engine.buyers(shop,id) VALUES ($1,$2)", r.shop, buyer)
			}
			if e != nil {
				return e
			}
		} else if c.Verified {
			if e = r.exec("UPDATE engine.buyers SET phone=$3,verified=true WHERE shop=$1 AND id=$2 AND (phone IS NULL OR phone=$3)", r.shop, buyer, c.Phone); e != nil {
				return e
			}
		}
		return r.exec("INSERT INTO engine.identities VALUES($1,$2,$3,$4)", r.shop, c.Issuer, c.Subject, buyer)
	})
	return buyer, err
}

func (r *request) auth(action string) (any, error) {
	ctx := r.Context()
	var in struct {
		Phone, Code, Password, State, Verifier string
		Identity                               claims
	}
	if e := r.read(&in); e != nil {
		return nil, e
	}
	phone := normalize(in.Phone)
	if action == "otp" || action == "login" || action == "verify" {
		if !mobile.MatchString(phone) {
			return nil, invalid
		}
	}
	var buyer string
	var err error
	switch action {
	case "identity":
		if r.config.IdentityIssuer == "" || in.Identity.Issuer != r.config.IdentityIssuer || in.Identity.Issuer == "inshopa-builtin" || in.Identity.Issuer == "customer-builtin" || in.Identity.Issuer == "sms" || in.Identity.Issuer == "google" {
			return nil, unauthorized
		}
		in.Identity.Phone = normalize(in.Identity.Phone)
		buyer, err = r.link(in.Identity, "")
	case "session", "logout", "password":
		if err = r.requireBuyer(); err != nil {
			return nil, err
		}
		if action == "logout" {
			_, err = r.DB.ExecContext(ctx, "DELETE FROM engine.sessions WHERE shop=$1 AND digest=$2", r.shop, digest(r.Header.Get("X-Session")))
			return object{"ok": err == nil}, err
		}
		if action == "session" {
			var verified bool
			err = r.DB.QueryRowContext(ctx, "SELECT verified FROM engine.buyers WHERE shop=$1 AND id=$2", r.shop, r.buyer).Scan(&verified)
			return object{"buyer": r.buyer, "verified": verified}, err
		}
		if len(in.Password) < 10 || len(in.Password) > 72 {
			return nil, invalid
		}
		hash, e := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
		if e != nil {
			return nil, e
		}
		err = r.atomic(func() error {
			return r.exec("UPDATE engine.buyers SET password_hash=$3 WHERE shop=$1 AND id=$2 AND verified", r.shop, r.buyer, string(hash))
		})
		return object{"ok": err == nil}, err
	case "login":
		var hash string
		if len(in.Password) > 72 || r.DB.QueryRowContext(ctx, "SELECT id,password_hash FROM engine.buyers WHERE shop=$1 AND phone=$2 AND verified", r.shop, phone).Scan(&buyer, &hash) != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
			return nil, unauthorized
		}
	case "otp":
		sms, e := r.config.sms()
		if e != nil {
			return nil, e
		}
		defer sms.CloseIdleConnections()
		n, e := rand.Int(rand.Reader, big.NewInt(1000000))
		if e != nil {
			return nil, e
		}
		code := fmt.Sprintf("%06d", n)
		result, e := r.DB.ExecContext(ctx, `INSERT INTO engine.challenges(shop,id,kind,digest,payload,expires) VALUES($1,$2,'sms',$3,'{}',now()+interval '3 minutes')
 ON CONFLICT(shop,id) DO UPDATE SET digest=excluded.digest,expires=excluded.expires,tries=0
 WHERE engine.challenges.expires<now()+interval '2 minutes'`, r.shop, digest(phone), mac(r.config.Key, phone+code))
		if e != nil {
			return nil, e
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return nil, conflict
		}
		if e = sms.Send(ctx, phone, code); e != nil {
			return nil, e
		}
		return object{"sent": true}, nil
	case "verify":
		var expected string
		err = r.DB.QueryRowContext(ctx, "UPDATE engine.challenges SET tries=tries+1 WHERE shop=$1 AND id=$2 AND kind='sms' AND expires>now() AND tries<5 RETURNING digest", r.shop, digest(phone)).Scan(&expected)
		if err != nil || !match(expected, mac(r.config.Key, phone+in.Code)) {
			return nil, unauthorized
		}
		if e := r.DB.QueryRowContext(ctx, "DELETE FROM engine.challenges WHERE shop=$1 AND id=$2 AND digest=$3 AND expires>now() RETURNING digest", r.shop, digest(phone), expected).Scan(&expected); e != nil {
			return nil, unauthorized
		}
		if r.Header.Get("X-Session") != "" {
			if e := r.requireBuyer(); e != nil {
				return nil, e
			}
		}
		buyer, err = r.link(claims{"sms", phone, phone, true}, r.buyer)
	case "google":
		g := r.config.Google
		if g.ClientID == "" || g.ClientSecret == "" || !trusted(g.RedirectURI) {
			return nil, invalid
		}
		if r.Header.Get("X-Session") != "" {
			if e := r.requireBuyer(); e != nil {
				return nil, e
			}
		}
		nonce, state, verifier := id(), id(), id()+id()
		target, e := g.Start(ctx, state, nonce, verifier)
		if e != nil {
			return nil, e
		}
		payload, _ := json.Marshal(object{"verifier": verifier, "buyer": r.buyer})
		_, err = r.DB.ExecContext(ctx, "INSERT INTO engine.challenges(shop,id,kind,digest,payload,expires) VALUES($1,$2,'google',$3,$4,now()+interval '5 minutes')", r.shop, digest(state), digest(nonce), string(payload))
		return object{"url": target, "state": state}, err
	case "google-return":
		var hash, verifier, active string
		if r.DB.QueryRowContext(ctx, `DELETE FROM engine.challenges WHERE shop=$1 AND id=$2 AND kind='google' AND expires>now() RETURNING digest,payload->>'verifier',payload->>'buyer'`, r.shop, digest(in.State)).Scan(&hash, &verifier, &active) != nil {
			return nil, unauthorized
		}
		if active != "" && (r.requireBuyer() != nil || active != r.buyer) {
			return nil, unauthorized
		}
		g, e := r.config.Google.Verify(ctx, in.Code, verifier, hash)
		if e != nil {
			return nil, unauthorized
		}
		buyer, err = r.link(claims{Issuer: "google", Subject: g.Subject}, active)
	default:
		return nil, invalid
	}
	if err != nil {
		return nil, err
	}
	result, err := r.issue(buyer)
	if action == "google-return" && r.buyerGrant != nil && err == nil {
		var verified bool
		if err = r.DB.QueryRowContext(ctx, "SELECT verified FROM engine.buyers WHERE shop=$1 AND id=$2", r.shop, buyer).Scan(&verified); err != nil {
			return nil, err
		}
		result.(object)["needs_phone"] = !verified
	}
	return result, err
}
