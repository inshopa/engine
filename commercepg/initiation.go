package commercepg

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"inshopa.ir/engine/commercepg/internal/dbquery"
	"inshopa.ir/engine/core/payments"
)

type Attempt struct {
	AttemptID, ShopID, OrderID, Provider, GatewayID, OriginalHost string
	AmountIrr                                                     int64
	IdempotencyKey, ProviderMode, CallbackUrl                     string
	BindingID                                                     sql.NullString
}
type PaymentKey struct{ ShopID, OrderID, AttemptID string }

var ErrStartConflict = errors.New("payment initiation evidence conflicts with persisted attempt")

func one(n int64, err error) error {
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStartConflict
	}
	return nil
}
func (s Store) CreateAttempt(ctx context.Context, in Attempt) error {
	return one(s.q.PaymentCreateAttempt(ctx, dbquery.PaymentCreateAttemptParams(in)))
}

// ClaimStart never calls the provider. The host commits before sending.
func ClaimStart(ctx context.Context, tx *sql.Tx, k PaymentKey, gateway string, amount int64, localMock bool, authorize func() (bool, error)) (bool, error) {
	q := dbquery.New(tx)
	order, err := q.LockStartOrder(ctx, dbquery.LockStartOrderParams{ShopID: k.ShopID, OrderID: k.OrderID})
	if err != nil {
		return false, err
	}
	a, err := q.LockStartAttempt(ctx, dbquery.LockStartAttemptParams(k))
	if err != nil {
		return false, err
	}
	if !payments.CanStart(a.Status, localMock && a.ProviderMode == "mock") {
		return false, nil
	}
	if a.ExpectedAmountIrr != amount || order.TotalIrr != amount || a.GatewayVersionID != gateway {
		return false, ErrStartConflict
	}
	allowed, err := authorize()
	if err != nil {
		return false, err
	}
	next, send := payments.ClaimStatus(a.Status, a.ProviderMode, order.Status, order.ExpiresAt, time.Now(), allowed, localMock)
	if next != a.Status {
		err = one(q.SetStartStatus(ctx, dbquery.SetStartStatusParams{ShopID: k.ShopID, AttemptID: k.AttemptID, PreviousStatus: a.Status, NextStatus: next}))
	}
	return send && err == nil, err
}

func optionalText(v string) sql.NullString { return sql.NullString{String: v, Valid: v != ""} }

// SaveStart serializes the start reply with callbacks and settlement. A
// merchant inquiry can bind a reference without advancing to pending.
func SaveStart(ctx context.Context, tx *sql.Tx, k PaymentKey, v payments.StartResult, keepUnknown bool) (bool, error) {
	if v.State == payments.Unknown {
		return false, nil
	}
	q := dbquery.New(tx)
	if _, err := q.LockStartOrder(ctx, dbquery.LockStartOrderParams{ShopID: k.ShopID, OrderID: k.OrderID}); err != nil {
		return false, err
	}
	a, err := q.LockStartAttempt(ctx, dbquery.LockStartAttemptParams(k))
	if err != nil {
		return false, err
	}
	if v.State == payments.Rejected || v.State == payments.NotStarted {
		if a.Status != "unknown" || a.ProviderReference.Valid || a.DigipayTicket.Valid {
			return false, nil
		}
		err = one(q.SetStartStatus(ctx, dbquery.SetStartStatusParams{ShopID: k.ShopID, AttemptID: k.AttemptID, PreviousStatus: a.Status, NextStatus: "failed"}))
		return err == nil, err
	}
	if v.State != payments.Started || v.Reference == "" {
		return false, ErrStartConflict
	}
	existing := a.ProviderReference
	var ticket, target sql.NullString
	ref := optionalText(v.Reference)
	if a.Provider == "digipay" {
		existing = a.DigipayTicket
		ticket = ref
		ref = sql.NullString{}
	}
	if a.Provider == "digipay" || a.Provider == "snapppay" || a.Provider == "torobpay" {
		target = optionalText(v.URL)
		if !target.Valid {
			return false, ErrStartConflict
		}
	}
	if existing.Valid && (existing.String != v.Reference || a.RedirectUrl != target) {
		return false, ErrStartConflict
	}
	if a.Status == "verified" && a.Provider == "digipay" && !existing.Valid {
		// A verified callback can win the race with ticket issuance.
		err = one(q.SaveStartReference(ctx, dbquery.SaveStartReferenceParams{ShopID: k.ShopID, AttemptID: k.AttemptID, PreviousStatus: a.Status, NextStatus: a.Status, Reference: a.ProviderReference, Ticket: ticket, Target: target}))
		return err == nil, err
	}
	if a.Status == "verified" || a.Status == "failed" {
		return false, nil
	}
	if existing.Valid && (a.Status == "pending" || keepUnknown) {
		return false, nil
	}
	if a.Status != "unknown" {
		return false, ErrStartConflict
	}
	next := "pending"
	if keepUnknown {
		next = "unknown"
	}
	err = one(q.SaveStartReference(ctx, dbquery.SaveStartReferenceParams{ShopID: k.ShopID, AttemptID: k.AttemptID, PreviousStatus: a.Status, NextStatus: next, Reference: ref, Ticket: ticket, Target: target}))
	return err == nil, err
}

func (s Store) SaveMellatReceipt(ctx context.Context, shop, attempt, token string, receipt int64) error {
	if receipt <= 0 || token == "" {
		return ErrStartConflict
	}
	return one(s.q.SaveMellatReceipt(ctx, dbquery.SaveMellatReceiptParams{ShopID: shop, AttemptID: attempt, Token: optionalText(token), Receipt: receipt}))
}
