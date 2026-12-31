package host

import (
	"database/sql"
	"encoding/json"
	"time"

	"inshopa.ir/engine/core/auth"
)

var buyerPolicy = auth.Policy{
	SessionTTL: 24 * time.Hour, OTPAttempts: 5,
	Password:         auth.PasswordPolicy{Format: "bcrypt", MinBytes: 10, MaxBytes: 72},
	PasswordAttempts: 10, PasswordWindow: 15 * time.Minute,
}

func normalize(phone string) string { return auth.Phone(phone) }
func mac(key, msg string) string    { return auth.MAC(key, msg) }

type claims struct {
	Issuer, Subject, Phone string
	Verified               bool
}

func (r *request) link(c claims, active string) (string, error) {
	var buyer string
	ctx := r.Context()
	if c.Issuer == "" || !auth.ValidSubject(c.Subject) || c.Verified && (c.Phone == "" || c.Phone != auth.Phone(c.Phone)) {
		return "", invalid
	}
	err := r.atomic(func() error {
		e := r.tx.QueryRowContext(ctx, "SELECT buyer FROM engine.identities WHERE shop=$1 AND issuer=$2 AND subject=$3 FOR UPDATE", r.shop, c.Issuer, c.Subject).Scan(&buyer)
		if e == nil {
			if !auth.CanLink(active, buyer) {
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
		if phone == "" {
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
		if !buyerPolicy.Password.Valid(in.Password) {
			return nil, invalid
		}
		hash, e := buyerPolicy.Password.Hash(in.Password)
		if e != nil {
			return nil, e
		}
		err = r.atomic(func() error {
			change := auth.Change{
				Verify: func() error {
					var owner string
					if e := r.tx.QueryRowContext(ctx, "SELECT buyer FROM engine.sessions WHERE shop=$1 AND digest=$2 AND expires>now() FOR UPDATE", r.shop, digest(r.Header.Get("X-Session"))).Scan(&owner); e != nil || owner != r.buyer {
						return unauthorized
					}
					return nil
				},
				Save: func() error {
					return r.exec("UPDATE engine.buyers SET password_hash=$3 WHERE shop=$1 AND id=$2 AND verified", r.shop, r.buyer, hash)
				},
				Revoke: func() error {
					_, e := r.tx.ExecContext(ctx, "DELETE FROM engine.sessions WHERE shop=$1 AND buyer=$2 AND digest<>$3", r.shop, r.buyer, digest(r.Header.Get("X-Session")))
					return e
				},
			}
			return change.Apply()
		})
		return object{"ok": err == nil}, err
	case "login":
		var hash string
		// Limit credential attempts per shop and phone, independently of OTP delivery.
		if r.DB.QueryRowContext(ctx, "SELECT id,password_hash FROM engine.buyers WHERE shop=$1 AND phone=$2 AND verified AND password_hash IS NOT NULL", r.shop, phone).Scan(&buyer, &hash) != nil {
			return nil, unauthorized
		}
		var attempts int
		e := r.DB.QueryRowContext(ctx, `INSERT INTO engine.challenges(shop,id,kind,digest,payload,expires,tries)
 VALUES($1,$2,'password','','{}',now()+make_interval(secs=>$3),1)
 ON CONFLICT(shop,id) DO UPDATE SET tries=CASE WHEN engine.challenges.expires<=now() THEN 1 ELSE least(engine.challenges.tries+1,$4) END,
 expires=CASE WHEN engine.challenges.expires<=now() THEN excluded.expires ELSE engine.challenges.expires END RETURNING tries`, r.shop, digest("password:"+phone), buyerPolicy.PasswordWindow.Seconds(), buyerPolicy.PasswordAttempts+1).Scan(&attempts)
		if e != nil {
			return nil, e
		}
		if !auth.WithinLimit(attempts, buyerPolicy.PasswordAttempts) || !buyerPolicy.Password.Verify(hash, in.Password) {
			return nil, unauthorized
		}
	case "otp":
		sms, e := r.config.sms()
		if e != nil {
			return nil, e
		}
		defer sms.CloseIdleConnections()
		code, e := auth.OTP()
		if e != nil {
			return nil, e
		}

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
		err = r.DB.QueryRowContext(ctx, "UPDATE engine.challenges SET tries=tries+1 WHERE shop=$1 AND id=$2 AND kind='sms' AND expires>now() AND tries<$3 RETURNING digest", r.shop, digest(phone), buyerPolicy.OTPAttempts).Scan(&expected)
		if err != nil || !auth.VerifyOTP(expected, r.config.Key, phone, in.Code) {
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
		state := id()
		flow, e := auth.Begin(ctx, g, state)
		if e != nil {
			return nil, e
		}
		payload, _ := json.Marshal(object{"verifier": flow.Verifier, "buyer": r.buyer})
		_, err = r.DB.ExecContext(ctx, "INSERT INTO engine.challenges(shop,id,kind,digest,payload,expires) VALUES($1,$2,'google',$3,$4,now()+interval '5 minutes')", r.shop, digest(state), flow.NonceHash, string(payload))
		return object{"url": flow.URL, "state": state}, err
	case "google-return":
		var hash, verifier, active string
		if r.DB.QueryRowContext(ctx, `DELETE FROM engine.challenges WHERE shop=$1 AND id=$2 AND kind='google' AND expires>now() RETURNING digest,payload->>'verifier',payload->>'buyer'`, r.shop, digest(in.State)).Scan(&hash, &verifier, &active) != nil {
			return nil, unauthorized
		}
		if active != "" && (r.requireBuyer() != nil || active != r.buyer) {
			return nil, unauthorized
		}
		g, e := auth.Complete(ctx, r.config.Google, in.Code, verifier, hash)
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
