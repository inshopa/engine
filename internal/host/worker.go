package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lib/pq"
	"inshopa.ir/engine/core/fault"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bale"
	"inshopa.ir/engine/providers/digipay"
	"inshopa.ir/engine/providers/reconcile"
)

func (r *request) enqueue(kind, key string, due time.Time) error {
	return r.exec(`INSERT INTO engine.jobs(shop,id,kind,payload,due) VALUES($1,$2,$3,jsonb_build_object('key',$4::text),$5)`, r.shop, kind+"-"+key, kind, key, due)
}
func (s *Server) Work(ctx context.Context) {
	for shop, cfg := range s.Config.Shops {
		if cfg.Events.Endpoint != "" {
			go s.eventWorker(ctx, shop, cfg.Events)
		}
	}
	if s.storage != nil {
		go func() {
			tick := time.NewTicker(time.Minute)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					if err := s.cleanupImages(ctx); err != nil {
						log.Printf("image cleanup failed (%T)", err)
					}
				}
			}
		}()
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	slots := make(chan struct{}, 8)
	shops := make([]string, 0, len(s.Config.Shops))
	for id := range s.Config.Shops {
		shops = append(shops, id)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		rows, e := s.DB.QueryContext(ctx, "SELECT shop,kind,payload->>'key' FROM engine.jobs WHERE due<=now() AND shop=ANY($1) ORDER BY due LIMIT 16", pq.Array(shops))
		if e != nil {
			continue
		}
		for rows.Next() {
			var shop, kind, key string
			if rows.Scan(&shop, &kind, &key) != nil {
				break
			}
			cfg, ok := s.Config.Shops[shop]
			if !ok {
				continue
			}
			select {
			case slots <- struct{}{}:
				go func() {
					defer func() { <-slots }()
					req, _ := http.NewRequestWithContext(ctx, "POST", "/", nil)
					r := &request{Server: s, Request: req, shop: shop, config: cfg}
					r.process(kind, key)
				}()
			default:
			}
		}
		rows.Close()
	}
}

// Claim before provider I/O. Only status 'new' may start a money operation.
// A lost response changes the next run to inquiry, never another initiation.
func (r *request) process(kind, key string) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	original := r.Request
	defer func() { r.Request = original }()
	r.Request = r.WithContext(ctx)
	job := kind + "-" + key
	var tries int
	if r.DB.QueryRowContext(ctx, `UPDATE engine.jobs SET tries=tries+1,payload=(payload-'wake') || '{"running":true}'::jsonb,due=now()+interval '60 seconds' WHERE shop=$1 AND id=$2 AND due<=now() RETURNING tries`, r.shop, job).Scan(&tries) != nil {
		return
	}
	done := false
	switch kind {
	case "refund-deadline":
		var scope string
		if err := r.DB.QueryRowContext(ctx, "SELECT commerce_id FROM shops WHERE id=$1", r.shop).Scan(&scope); err == nil {
			done = commercepg.New(r.DB).MarkRefundOverdue(ctx, scope, key) == nil
		}
	case "expire":
		done = r.expire(key) == nil
	case "digipay_deliver":
		done = r.deliverDigi(key)
	case "payment":
		done = r.pay(key)
	case "refund":
		done = r.refund(key)
	case "cancel":
		done = r.cancelGateway(key)
	}
	// A callback records a wake-up without breaking a live lease. Consume
	// it after the provider call, including when a late receipt raced a stop.
	if done {
		result, err := r.DB.ExecContext(ctx, `DELETE FROM engine.jobs WHERE shop=$1 AND id=$2 AND tries=$3 AND NOT payload ? 'wake'`, r.shop, job, tries)
		if err != nil {
			return
		}
		if n, _ := result.RowsAffected(); n == 1 {
			return
		}
	}
	r.DB.ExecContext(ctx, `UPDATE engine.jobs SET due=CASE WHEN payload ? 'wake' THEN now() ELSE now()+make_interval(secs=>$4) END,
 payload=payload-'running'-'wake' WHERE shop=$1 AND id=$2 AND tries=$3`, r.shop, job, tries, payments.RetryDelay(tries, 256*time.Second).Seconds())
}

var errOriginalGateway = fmt.Errorf("%w: original credentials unavailable", conflict)

func (s Shop) originalGateway(provider, fingerprint string) (Gateway, bool) {
	if g, ok := s.Gateways[provider]; ok && g.fingerprint() == fingerprint {
		return g, true
	}
	for _, old := range s.PreviousGateways[provider] {
		if old.validHistorical(provider) && old.fingerprint() == fingerprint {
			return old, true
		}
	}
	return Gateway{}, false
}

// Resolve using the version bound at purchase, including when a job was
// queued before a rotation. A missing version never selects the new account.
func (r *request) remoteGateway(ctx context.Context, scope, attempt, op string) (Gateway, bool, error) {
	var provider, fingerprint string
	err := r.tx.QueryRowContext(ctx, `SELECT a.provider,g.fingerprint FROM payment_attempts a JOIN gateway_settings g ON (g.shop_id,g.id)=(a.shop_id,a.gateway_version_id) WHERE a.shop_id=$1 AND a.id=$2`, scope, attempt).Scan(&provider, &fingerprint)
	if err != nil {
		return Gateway{}, false, err
	}
	g, ok := r.config.originalGateway(provider, fingerprint)
	held, err := commercepg.New(r.tx).ReviewOperation(ctx, scope, attempt, op, fingerprint, ok)
	return g, held, err
}

func (r *request) reviewedAttempt(key, op string) (operation, string, bool) {
	a, status, e := r.load(key)
	if e != nil && !errors.Is(e, errOriginalGateway) {
		return a, status, false
	}
	held, err := commercepg.New(r.DB).ReviewOperation(r.Context(), a.Scope, key, op, a.GatewayID, e == nil)
	return a, status, e == nil && err == nil && !held
}

func (r *request) load(key string) (operation, string, error) {
	a := operation{Attempt: key, Shop: r.shop}
	var details []byte
	var status, fingerprint string
	var ping int64
	e := r.DB.QueryRowContext(r.Context(), `SELECT a.shop_id,a.gateway_version_id,a.provider,a.order_id,a.status,coalesce(a.provider_reference,''),a.expected_amount_irr,a.details,g.fingerprint,a.callback_url,coalesce(a.bank_order_id,0),coalesce(a.mellat_sale_reference_id,0),coalesce(a.payping_candidate,0)
 FROM engine.payment_attempts a JOIN engine.gateway_settings g ON g.shop_id=a.shop_id AND g.id=a.gateway_version_id JOIN engine.orders o ON o.shop_id=a.shop_id AND o.id=a.order_id WHERE a.shop_id=shop_uuid($1) AND a.id=$2`, r.shop, key).Scan(&a.Scope, &a.GatewayID, &a.Provider, &a.Order, &status, &a.Reference, &a.Amount, &details, &fingerprint, &a.Callback, &a.BankOrder, &a.MellatReceipt, &ping)
	if e != nil {
		return a, status, e
	}
	r.scope = a.Scope
	g, ok := r.config.originalGateway(a.Provider, fingerprint)
	if !ok {
		return a, status, errOriginalGateway
	}
	r.config.Gateways = maps.Clone(r.config.Gateways)
	r.config.Gateways[a.Provider] = g
	var d struct {
		Return     url.Values
		Candidates map[string]url.Values
	}
	if json.Unmarshal(details, &d) != nil {
		return a, status, invalid
	}
	a.Return = d.Return
	if g.Endpoint == "" && a.Provider == "payping" && ping > 0 {
		a.Return = url.Values{"paymentCode": {a.Reference}, "paymentRefId": {fmt.Sprint(ping)}}
	}
	if g.Endpoint == "" && payments.ReceiptCandidates(a.Provider) {
		for _, key := range slices.Sorted(maps.Keys(d.Candidates)) {
			candidate := d.Candidates[key]
			if len(candidate) == 0 {
				continue
			}
			if a.Provider == "behpardakht" {
				if _, ok := reconcile.MellatReceipt(candidate, a.BankOrder, a.Reference, a.MellatReceipt); !ok {
					continue
				}
			}
			a.Candidates = append(a.Candidates, candidate)
		}
		if len(a.Candidates) > 0 {
			a.Return = a.Candidates[0]
		}
	}
	return a, status, nil
}
func (a operation) callback(status string) reconcile.Callback {
	return reconcile.Callback{Mode: a.Provider, Attempt: a.Attempt, Amount: a.Amount, BankOrder: a.BankOrder, Status: status, Reference: a.Reference, Receipt: a.MellatReceipt}
}
func (a operation) work(status string, g Gateway) payments.PaymentWork {
	if g.Endpoint == "" {
		return a.callback(status).Work(len(a.Return) > 0)
	}
	return payments.PaymentWork{Status: status, HasCallback: len(a.Return) > 0, BoundReference: a.Reference != "", CanInquire: g.Inquiry}
}
func (r *request) pay(key string) bool {
	ctx := r.Context()
	a, status, e := r.load(key)
	if e != nil {
		return false
	}
	g := r.config.Gateways[a.Provider]
	work := a.work(status, g)
	if status == "pending" && (a.Provider == "bale" || a.Provider == "saman") {
		return true
	}
	run := func(operation string) (bool, error) {
		a.Operation = operation
		return r.executeCustomPayment(key, status, g, a), nil
	}
	work.Claim = func() (bool, error) {
		var send bool
		err := r.atomic(func() error {
			var err error
			send, err = commercepg.ClaimStart(ctx, r.tx, a.paymentKey(), a.GatewayID, a.Amount, false, func() (bool, error) {
				var valid bool
				err := r.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gateway_settings WHERE shop_id=shop_uuid($1) AND shop_id=$2 AND id=$3 AND fingerprint=$4 FOR SHARE)`, r.shop, a.Scope, a.GatewayID, g.fingerprint()).Scan(&valid)
				return valid, err
			})
			return err
		})
		return send, err
	}
	if g.Endpoint == "" {
		a.OperationID = key
		a.InquiryOnly = status == "failed"
		done, err := work.Execute(payments.Cycle{
			Claim: work.Claim,
			Submit: func() (payments.StartResult, error) {
				a.Operation = "start"
				if payments.NeedsBasket(a.Provider) {
					basket, err := commercepg.New(r.DB).PaymentBasket(ctx, a.Scope, a.Order, g.Snapp.Category)
					if err != nil {
						return payments.StartResult{State: payments.NotStarted}, nil
					}
					a.Basket = basket
				}
				return g.start(ctx, a, r.paymentTransport)
			},
			Save: func(v payments.StartResult) error { return r.persistStart(a, v) },
			Check: func(op string) (payments.Evidence, error) {
				a.Operation = op
				r.bindReceipts(&a)
				v, e := g.call(ctx, a, r.paymentTransport)
				if e == nil && v.discardReceipt {
					if n, _ := reconcile.PaypingReceipt(a.Return, nil, a.Reference); n > 0 {
						e = commercepg.New(r.DB).ForgetPayping(ctx, a.Scope, key, n)
					}
				}
				return payments.Evidence{AttemptID: key, Reference: v.Reference, Amount: v.Amount, Outcome: v.Outcome}, e
			},
			Apply: r.settle,
		})
		return err == nil && done
	}
	work.Start = func() (bool, error) { return run("start") }
	work.Reconcile = run
	done, err := payments.RunPayment(work)
	return err == nil && done
}
func (a operation) paymentKey() commercepg.PaymentKey {
	return commercepg.PaymentKey{ShopID: a.Scope, OrderID: a.Order, AttemptID: a.Attempt}
}
func (r *request) persistStart(a operation, v payments.StartResult) error {
	return r.atomic(func() error {
		changed, err := commercepg.SaveStart(r.Context(), r.tx, a.paymentKey(), v, false)
		if err != nil || !changed || v.State != payments.Started || r.config.Gateways[a.Provider].Endpoint == "" {
			return err
		}
		info, err := json.Marshal(object{"url": v.URL, "form": v.Form})
		if err != nil {
			return err
		}
		var saved string
		return r.tx.QueryRowContext(r.Context(), "UPDATE payment_attempts SET details=details || $3::jsonb WHERE shop_id=$1 AND id=$2 RETURNING id", a.Scope, a.Attempt, string(info)).Scan(&saved)
	})
}

func (r *request) bindReceipts(a *operation) {
	ctx, key := r.Context(), a.Attempt
	a.saveReceipt = func(n int64) error { return commercepg.New(r.DB).SaveMellatReceipt(ctx, a.Scope, key, a.Reference, n) }
	a.reject = func(code string) error {
		_, err := r.DB.ExecContext(ctx, `UPDATE engine.payment_attempts SET details=jsonb_set(details,'{candidates}',(details->'candidates')||jsonb_build_object($3::text,'{}'::jsonb)) WHERE shop_id=$1 AND id=$2 AND status IN ('pending','unknown')`, a.Scope, key, code)
		return err
	}
}
func (r *request) executeCustomPayment(key, status string, g Gateway, a operation) bool {
	ctx := r.Context()
	a.OperationID = key
	a.InquiryOnly = status == "failed"
	v, e := g.call(ctx, a, r.paymentTransport)
	if e != nil {
		return false
	}
	if a.Operation == "start" || status == "unknown" {
		state := payments.Started
		if v.Outcome == "rejected" && a.Operation == "start" {
			state = payments.Rejected
		}
		if e = r.persistStart(a, payments.StartResult{State: state, Reference: v.Reference, URL: v.URL, Form: v.Form}); e != nil {
			return false
		}
		if state == payments.Rejected {
			return true
		}
	}
	if !payments.Final(v.Outcome) {
		return false
	}
	ok, e := payments.Verification(v.Outcome, nil, func(outcome string) (bool, error) {
		return r.settle(payments.Evidence{AttemptID: key, Reference: v.Reference, Amount: v.Amount, Outcome: outcome})
	})
	return e == nil && ok
}
func (s *Server) callback(w http.ResponseWriter, req *http.Request) {
	shop, key := req.PathValue("shop"), req.PathValue("id")
	if _, ok := s.Config.Shops[shop]; !ok {
		respond(w, nil, unauthorized)
		return
	}
	var mapped string
	if err := s.DB.QueryRowContext(req.Context(), "SELECT mapped FROM imported_ids WHERE shop=$1 AND entity='attempts' AND original=$2", shop, key).Scan(&mapped); err == nil {
		key = mapped
	} else if err != sql.ErrNoRows {
		respond(w, nil, err)
		return
	}
	r := &request{Server: s, Request: req, shop: shop, config: s.Config.Shops[shop]}
	req.Body = http.MaxBytesReader(w, req.Body, 16384)
	a, status, e := r.load(key)
	expected := r.Config.PublicURL + "/return/" + shop + "/" + key
	actor, _ := req.Context().Value(actorKey{}).(*request)
	if actor != nil && actor.buyerGrant != nil {
		expected = "https://" + actor.buyerHost() + "/payments/engine/" + actor.linkID() + "/" + key
		if a.Provider == "snapppay" || a.Provider == "torobpay" {
			expected += "?provider=" + a.Provider
		}
	}
	if e != nil || (actor != nil || strings.Contains(a.Callback, "/payments/engine/")) && a.Callback != expected || req.ParseForm() != nil || a.Provider == "bale" || a.Provider == "saman" {
		respond(w, nil, invalid)
		return
	}
	g := r.config.Gateways[a.Provider]
	if g.Endpoint != "" {
		// Custom contracts own their form fields and inquiry capabilities.
		late := a.work(status, g).CanRecheck()
		if status != "verified" && (status != "failed" || late) {
			for _, vs := range req.Form {
				if len(vs) != 1 {
					respond(w, nil, invalid)
					return
				}
			}
			if status != "pending" && !late {
				respond(w, nil, conflict)
				return
			}
			e = r.saveReturn(key, reconcile.ReturnEvidence{Fields: req.Form, Late: late})
			if e == nil {
				r.process("payment", key)
			}
		}
	} else {
		cb := a.callback(status)
		e = cb.Run(req.Method, req.Form, req.PostForm, reconcile.CallbackHost{
			BindZibal: func(ref string) error { return r.bindZibal(a, ref, false) },
			Persist: func(v reconcile.ReturnEvidence) error {
				if v.Action == reconcile.VerifyPayping {
					return r.atomic(func() error {
						if _, err := commercepg.New(r.tx).PaypingCandidate(r.Context(), a.Scope, key, a.Reference, v.Receipt); err != nil {
							return err
						}
						return r.wakePayment(key)
					})
				}
				return r.saveReturn(key, v)
			},
			Check: func(v reconcile.ReturnEvidence) error {
				if v.Action == reconcile.PollSaved {
					if err := r.saveReturn(key, v); err != nil {
						return err
					}
				}
				r.process("payment", key)
				return nil
			},
		})
		if errors.Is(e, reconcile.ErrInvalidReturn) || errors.Is(e, reconcile.ErrWrongReference) {
			e = invalid
		}
	}
	if e == nil {
		if result, current, err := r.load(key); err == nil && result.Order == a.Order {
			status = current
		}
	}
	respond(w, object{"attempt": key, "status": status}, e)
}

func (r *request) saveReturn(key string, v reconcile.ReturnEvidence) error {
	return r.atomic(func() error {
		lateReceipt := v.Late && v.Action == reconcile.VerifyPayping
		if v.Late && !lateReceipt {
			return r.wakePayment(key)
		}
		data, err := json.Marshal(v.Fields)
		if err != nil {
			return err
		}
		if e := r.exec(`UPDATE engine.payment_attempts SET details=CASE
 WHEN $4::text<>'' THEN jsonb_set(details,'{candidates}',jsonb_build_object($4::text,$3::jsonb)||coalesce(details->'candidates','{}'::jsonb))
 WHEN provider='snapppay' AND details#>>'{return,state,0}'='OK' THEN details
 ELSE jsonb_set(details,'{return}',$3::jsonb) END
 WHERE shop_id=shop_uuid($1) AND id=$2 AND (status IN ('pending','unknown') OR ($5 AND status='failed'))`, r.shop, key, string(data), v.Candidate, lateReceipt); e != nil {
			return e
		}
		return r.wakePayment(key)
	})
}

func (s *Server) bale(w http.ResponseWriter, req *http.Request) {
	shop, key := req.PathValue("shop"), req.PathValue("id")
	if _, ok := s.Config.Shops[shop]; !ok {
		respond(w, nil, unauthorized)
		return
	}
	var mapped string
	if err := s.DB.QueryRowContext(req.Context(), "SELECT mapped FROM imported_ids WHERE shop=$1 AND entity='attempts' AND original=$2", shop, key).Scan(&mapped); err == nil {
		key = mapped
	} else if err != sql.ErrNoRows {
		respond(w, nil, err)
		return
	}
	secret, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok || len(secret) < 32 {
		respond(w, nil, unauthorized)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, 4096)
	r := &request{Server: s, Request: req, shop: shop, config: s.Config.Shops[shop]}
	a, status, e := r.load(key)
	var in struct {
		Payload, Receipt, Currency string
		Amount                     int64
	}
	missing := errors.Is(e, errOriginalGateway)
	if (e != nil && !missing) || a.Provider != "bale" || r.read(&in) != nil {
		respond(w, nil, invalid)
		return
	}
	if missing {
		// Only a key authenticated when this exact invoice was issued may
		// submit evidence during a configuration outage.
		var proof string
		if s.DB.QueryRowContext(req.Context(), "SELECT coalesce(details->>'baleKeyHash','') FROM payment_attempts WHERE shop_id=$1 AND id=$2 AND gateway_version_id=$3", a.Scope, key, a.GatewayID).Scan(&proof) != nil || !match(proof, digest(secret)) {
			respond(w, nil, unauthorized)
			return
		}
	} else if g := r.config.Gateways["bale"]; g.Endpoint != "" || !match(secret, g.Secret) {
		respond(w, nil, unauthorized)
		return
	}
	payload := key + "." + mac(secret, shop+":"+key)
	if missing && in.Receipt == "" {
		respond(w, nil, conflict)
		return
	}
	if status == "pending" && match(payload, in.Payload) && bale.ValidReceipt(in.Amount, a.Amount, in.Currency, in.Receipt) {
		held, err := commercepg.New(s.DB).ReviewOperation(req.Context(), a.Scope, key, "bale", in.Receipt, !missing)
		if err != nil {
			respond(w, nil, err)
			return
		}
		if held {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			respond(w, object{"error": "ORIGINAL_CREDENTIALS_REVIEW_REQUIRED"}, nil)
			return
		}
	}
	if missing {
		respond(w, nil, invalid)
		return
	}
	bill := bale.Invoice{Attempt: key, Status: status, Payload: payload, Amount: a.Amount}
	if in.Receipt == "" {
		if in.Payload != "" || in.Amount != 0 || in.Currency != "" {
			respond(w, nil, invalid)
			return
		}
		var state string
		var expires, now time.Time
		if err := s.DB.QueryRowContext(req.Context(), "SELECT status,expires_at,now() FROM engine.orders WHERE shop_id=shop_uuid($1) AND id=$2", shop, a.Order).Scan(&state, &expires, &now); err != nil || !bill.Open(state, expires, now) {
			respond(w, nil, conflict)
			return
		}
		if _, err := s.DB.ExecContext(req.Context(), `UPDATE payment_attempts SET details=jsonb_set(details,'{baleKeyHash}',to_jsonb($3::text)) WHERE shop_id=$1 AND id=$2 AND status='pending'`, a.Scope, key, digest(secret)); err != nil {
			respond(w, nil, err)
			return
		}
		respond(w, object{"payload": payload, "currency": "IRR", "amount": a.Amount}, nil)
		return
	}
	done, e := bill.Record(in.Payload, in.Currency, in.Receipt, in.Amount, r.settle)
	if errors.Is(e, bale.ErrReceipt) || errors.Is(e, bale.ErrClosed) {
		e = invalid
	}
	var pg *pq.Error
	if errors.Is(e, fault.Conflict) || errors.As(e, &pg) && pg.Code == "23505" {
		e = conflict
	}
	respond(w, object{"recorded": done}, e)
}

func (r *request) admin(action string) (any, error) {

	var in struct {
		Charge, Key, Attempt, Outcome, TrackID string
		Amount                                 int64
	}
	if r.read(&in) != nil {
		return nil, invalid
	}
	ctx := r.Context()
	if action == "zibal-recover" {
		a, status, e := r.load(in.Attempt)
		if e != nil || a.Provider != "zibal" || status != "unknown" {
			return nil, conflict
		}
		if e = r.manualZibalReference(a, status, url.Values{"trackId": {in.TrackID}}); e != nil {
			return nil, e
		}
		r.process("payment", a.Attempt)
		return object{"attempt": a.Attempt}, nil
	}
	if action == "payment-review" {
		a, status, e := r.load(in.Attempt)
		if e != nil || a.Provider != "saman" || !r.config.Gateways["saman"].Sandbox || status != "pending" {
			return nil, invalid
		}
		return r.settle(payments.Evidence{AttemptID: in.Attempt, Outcome: in.Outcome, Reference: a.Reference, Amount: a.Amount})
	}
	if !identifier.MatchString(in.Key) {
		return nil, invalid
	}
	if action == "refund-confirm" {
		if in.Outcome != "success" && in.Outcome != "failed" {
			return nil, invalid
		}
		err := r.atomic(func() error {
			return r.exec("UPDATE engine.refunds SET status=$3,settled_at=CASE WHEN $3='success' THEN coalesce(settled_at,now()) END WHERE shop=$1 AND id=$2 AND status IN ('manual',$3)", r.shop, in.Key, in.Outcome)
		})
		return object{"status": in.Outcome}, err
	}
	if action == "refund-status" {
		var status, reason string
		e := r.DB.QueryRowContext(ctx, `SELECT f.status,coalesce(h.reason,'') FROM engine.refunds f JOIN verified_charges c ON (c.shop_id,c.id)=(f.shop_id,f.charge) LEFT JOIN payment_operation_reviews h ON h.shop_id=c.shop_id AND h.attempt_id=c.attempt_id AND h.operation='refund:'||f.id AND h.reviewed_at IS NULL WHERE f.shop=$1 AND f.id=$2`, r.shop, in.Key).Scan(&status, &reason)
		if reason != "" {
			return object{"status": "held", "reason": reason}, e
		}
		return object{"status": status}, e
	}
	if in.Amount <= 0 {
		return nil, invalid
	}
	err := r.atomic(func() error {
		var limit, used int64
		var scope, attempt string
		if e := r.tx.QueryRowContext(ctx, `SELECT c.amount_irr,a.shop_id,a.id FROM engine.verified_charges c JOIN engine.payment_attempts a ON (a.shop_id,a.id)=(c.shop_id,c.attempt_id)
 WHERE c.shop_id=shop_uuid($1) AND c.id=$2 FOR UPDATE OF c`, r.shop, in.Charge).Scan(&limit, &scope, &attempt); e != nil {
			return e
		}
		var old string
		var amount int64
		e := r.tx.QueryRowContext(ctx, "SELECT charge,amount FROM engine.refunds WHERE shop=$1 AND id=$2", r.shop, in.Key).Scan(&old, &amount)
		if e == nil {
			if old != in.Charge || amount != in.Amount {
				return conflict
			}
			return nil
		}
		if e != sql.ErrNoRows {
			return e
		}
		if used, e = r.refundTotal(ctx, attempt); e != nil {
			return e
		}
		if !payments.FitsRefund(limit, used, in.Amount) {
			return conflict
		}
		gateway, held, e := r.remoteGateway(ctx, scope, attempt, "refund:"+in.Key)
		if e != nil {
			return e
		}
		state := "manual"
		if held {
			state = "new"
		} else if gateway.Endpoint != "" && gateway.Refund {
			state = "new"
		}
		if e = r.exec("INSERT INTO engine.refunds(shop,id,charge,amount,status) VALUES ($1,$2,$3,$4,$5)", r.shop, in.Key, in.Charge, in.Amount, state); e != nil {
			return e
		}
		if state == "new" {
			return r.enqueue("refund", in.Key, time.Now())
		}
		return nil
	})
	return object{"refund": in.Key}, err
}

// Cancellation is local first. Keep payment reconciliation independent so
// a late capture is still recorded and can be refunded.
func (r *request) cancelGateway(key string) bool {
	a, status, ok := r.reviewedAttempt(key, "cancel")
	if !ok {
		return false
	}
	if status == "initiating" || status == "verified" || status == "failed" {
		return true
	}
	g := r.config.Gateways[a.Provider]
	if g.Endpoint == "" || !g.Cancel {
		return true
	}
	if status == "unknown" {
		return !g.Inquiry
	}
	a.OperationID = "cancel:" + key
	a.Return = nil
	var claimed string
	e := r.DB.QueryRowContext(r.Context(), `UPDATE engine.payment_attempts SET details=jsonb_set(details,'{cancellation}','"unknown"')
 WHERE shop_id=shop_uuid($1) AND id=$2 AND status='pending' AND NOT details ? 'cancellation' RETURNING id`, r.shop, key).Scan(&claimed)
	state := "new"
	if e == sql.ErrNoRows {
		// A prior worker may have submitted cancellation before losing the response.
		state = "unknown"
	} else if e != nil {
		return false
	}
	a.Operation = payments.NextWork("cancel", state, g.Inquiry, false)
	if a.Operation == "stop" {
		return true
	}
	v, e := g.custom(r.Context(), a)
	if e != nil || !payments.Final(v.Outcome) {
		return false
	}
	_, e = r.DB.ExecContext(r.Context(), `UPDATE engine.payment_attempts SET details=jsonb_set(details,'{cancellation}',to_jsonb($3::text)) WHERE shop_id=shop_uuid($1) AND id=$2`, r.shop, key, v.Outcome)
	return e == nil
}

func (r *request) refund(key string) bool {
	ctx := r.Context()
	var attempt, status string
	var amount int64
	if r.DB.QueryRowContext(ctx, `SELECT c.attempt_id,f.status,f.amount FROM engine.refunds f JOIN engine.verified_charges c ON (c.shop_id,c.id)=(f.shop_id,f.charge) WHERE f.shop=$1 AND f.id=$2`, r.shop, key).Scan(&attempt, &status, &amount) != nil {
		return false
	}
	a, _, ok := r.reviewedAttempt(attempt, "refund:"+key)
	if !ok {
		return false
	}
	g := r.config.Gateways[a.Provider]
	if g.Endpoint == "" || !g.Refund {
		// A previously unresolved version may turn out to be manual. Only
		// untouched requests can transition to manual confirmation.
		if status != "new" {
			return status != "unknown"
		}
		_, err := r.DB.ExecContext(ctx, "UPDATE engine.refunds SET status='manual' WHERE shop=$1 AND id=$2 AND status='new'", r.shop, key)
		return err == nil
	}
	a.OperationID = fmt.Sprintf("refund:%s", key)
	a.Amount = amount
	a.Return = nil
	a.Operation = payments.NextWork("refund", status, g.Inquiry, false)
	if a.Operation == "stop" {
		return true
	}
	if a.Operation == "refund" {
		result, e := r.DB.ExecContext(ctx, "UPDATE engine.refunds SET status='unknown' WHERE shop=$1 AND id=$2 AND status='new'", r.shop, key)
		if e != nil {
			return false
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return false
		}
	}
	v, e := g.custom(ctx, a)
	if e != nil || !payments.Final(v.Outcome) {
		return false
	}
	_, e = r.DB.ExecContext(ctx, "UPDATE engine.refunds SET status=$3,settled_at=CASE WHEN $3='success' THEN coalesce(settled_at,now()) END WHERE shop=$1 AND id=$2 AND status='unknown'", r.shop, key, v.Outcome)
	return e == nil
}

func (r *request) deliverDigi(key string) bool {
	a, status, err := r.load(key)
	if err != nil || status != "verified" || a.Provider != "digipay" {
		return false
	}
	g := r.config.Gateways[a.Provider]
	if g.Endpoint != "" {
		return false
	}
	var date int64
	if err := r.DB.QueryRowContext(r.Context(), "SELECT (payload->>'date')::bigint FROM jobs WHERE shop=$1 AND id=$2", r.shop, "digipay_deliver-"+key).Scan(&date); err != nil {
		return false
	}
	rows, err := commercepg.New(r.DB).Items(r.Context(), a.Order)
	return err == nil && reconcile.DeliverDigi(r.Context(), digipay.Client{Transport: r.paymentTransport}, g.Digi, a.Order, a.Reference, date, rows) == nil
}
