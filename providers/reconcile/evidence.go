// Package reconcile binds provider evidence to the persisted payment attempt.
// Hosts own credentials, transports, transaction boundaries and UI errors.
package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"inshopa.ir/engine/providers/payping"
	"inshopa.ir/engine/providers/zarinpal"
	"inshopa.ir/engine/providers/zibal"
)

type Binding int

const (
	Unconfirmed Binding = iota
	Mismatch
	Matched
)

func Reference(p zibal.Payment, v zibal.Evidence, requireVerified bool) Binding {
	if v.TrackID > 0 && v.TrackID != p.TrackID || v.AmountIRR > 0 && v.AmountIRR != p.AmountIRR || v.OrderID != "" && v.OrderID != p.OrderID || v.Result == 203 || v.State == zibal.StateFailed {
		return Mismatch
	}
	if v.MatchesReference(p, requireVerified) {
		return Matched
	}
	return Unconfirmed
}

func Zibal(p zibal.Payment, v zibal.Evidence) string {
	switch v.State {
	case zibal.StateVerified:
		if v.TrackID == p.TrackID && v.AmountIRR == p.AmountIRR && v.OrderID == p.OrderID && v.StatusKnown && v.Status == 1 {
			return "success"
		}
		return "unknown"
	case zibal.StateFailed:
		if v.TrackID == p.TrackID && (v.AmountIRR == 0 || v.AmountIRR == p.AmountIRR) && (v.OrderID == "" || v.OrderID == p.OrderID) {
			return "failed"
		}
		return "unknown"
	case zibal.StatePending:
	default:
		return "unknown"
	}
	return "pending"
}

type ZarinpalClient interface {
	Inquiry(context.Context, string, string) (zarinpal.Result, error)
	Verify(context.Context, string, string, int64) (zarinpal.Result, error)
}

func Zarinpal(ctx context.Context, c ZarinpalClient, merchant, ref string, amount int64) (string, error) {
	x, err := c.Inquiry(ctx, merchant, ref)
	if err != nil || x.Code != 100 {
		return "pending", err
	}
	switch x.Status {
	case "FAILED", "REVERSED":
		return "failed", nil
	case "PAID", "VERIFIED":
		y, err := c.Verify(ctx, merchant, ref, amount)
		if err != nil {
			return "pending", err
		}
		if y.Code == 100 && y.ReferenceID > 0 || y.Code == 101 && (y.ReferenceID > 0 || x.Status == "VERIFIED") {
			return "success", nil
		}
	}
	return "pending", nil
}

type PaypingClient interface {
	Report(context.Context, string, string) (payping.Report, error)
	Verify(context.Context, string, string, int64, int64) (payping.Payment, error)
}

// Report is in rials, verification is in tomans.
// Retire only the individual candidate contradicted by Verify. Neither
// a transport failure nor an inconclusive report disproves a receipt.
func Payping(ctx context.Context, c PaypingClient, token, code, attempt string, amount int64, receipts []int64, forget func(int64) error) (string, error) {
	if !payping.ValidAmountIRR(amount) {
		return "unknown", nil
	}
	verify := func(n int64) (bool, error) {
		y, e := c.Verify(ctx, token, code, n, amount)
		if e != nil {
			return false, e
		}
		// A successful HTTP exchange can contain null or a partial object.
		// Missing proof cannot contradict the saved candidate.
		if strings.TrimSpace(y.ClientRefID) == "" || strings.TrimSpace(y.Code) == "" || y.Amount <= 0 || y.PaymentRefID <= 0 {
			return false, errors.New("incomplete PayPing verification")
		}
		return y.ClientRefID == attempt && y.Code == code && y.Amount == amount/10 && y.PaymentRefID == n, nil
	}
	for _, receipt := range receipts {
		ok, err := verify(receipt)
		if ok {
			return "success", nil
		}
		if err == nil && forget != nil {
			if e := forget(receipt); e != nil {
				return "", &receiptError{e}
			}
		}
	}
	v, e := c.Report(ctx, token, code)
	if e != nil {
		return "", e
	}
	if v.Code != code || v.ClientRefID != attempt || v.Amount != amount || v.Status == nil {
		return "pending", nil
	}
	switch *v.Status {
	case 10, 30:
		return "failed", nil
	case 15, 25:
		return "success", nil
	case 5:
		n, err := strconv.ParseInt(v.RefID, 10, 64)
		if err == nil && n > 0 && !slices.Contains(receipts, n) {
			ok, err := verify(n)
			if err != nil {
				return "", err
			}
			if ok {
				return "success", nil
			}
		}
	}
	return "pending", nil
}

type receiptError struct{ error }

var ErrWrongReference = errors.New("payment reference mismatch")
var ErrInvalidReturn = errors.New("malformed payment callback")

func Authority(form url.Values, saved string) error {
	if len(form["Authority"]) > 1 {
		return ErrInvalidReturn
	}
	if v := form.Get("Authority"); v != "" && v != saved {
		return ErrWrongReference
	}
	return nil
}

// PaypingReceipt accepts either the original POST or filtered BFF fields.
func PaypingReceipt(form, post url.Values, saved string) (int64, error) {
	for _, k := range []string{"paymentCode", "paymentRefId", "status", "data"} {
		if len(form[k]) > 1 {
			return 0, ErrInvalidReturn
		}
	}
	code, ref := form.Get("paymentCode"), form.Get("paymentRefId")
	if raw := post.Get("data"); raw != "" && post.Get("status") == "1" {
		var in struct {
			Code string      `json:"paymentCode"`
			Ref  json.Number `json:"paymentRefId"`
		}
		if code != "" || ref != "" || json.Unmarshal([]byte(raw), &in) != nil || in.Code == "" {
			return 0, ErrInvalidReturn
		}
		code, ref = in.Code, in.Ref.String()
	}
	if code == "" && ref == "" {
		return 0, nil
	}
	if saved == "" || code != saved {
		return 0, ErrWrongReference
	}
	n, err := strconv.ParseInt(ref, 10, 64)
	if err != nil || n <= 0 {
		return 0, ErrInvalidReturn
	}
	return n, nil
}

func ZibalInput(merchant, attempt, reference string, amount int64) (zibal.Payment, error) {
	n, err := strconv.ParseInt(reference, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != reference || amount <= 0 || attempt == "" {
		return zibal.Payment{}, zibal.ErrInput
	}
	return zibal.Payment{Merchant: merchant, TrackID: n, OrderID: attempt, AmountIRR: amount}, nil
}

type ZibalVerifier interface {
	Verify(context.Context, zibal.Payment) (zibal.Evidence, error)
}

func (a Callback) VerifyZibal(ctx context.Context, c ZibalVerifier, merchant string) (string, error) {
	p, err := ZibalInput(merchant, a.Attempt, a.Reference, a.Amount)
	if err != nil {
		return "", err
	}
	return CheckZibal(ctx, c, p)
}

func (a Callback) BindZibal(ctx context.Context, c interface {
	Inquiry(context.Context, zibal.Payment) (zibal.Evidence, error)
}, merchant, candidate string, requireVerified bool) (Binding, error) {
	if a.Mode != "zibal" && a.Mode != "zibal_sandbox" || a.Reference != "" && a.Reference != candidate {
		return Mismatch, zibal.ErrInput
	}
	p, err := ZibalInput(merchant, a.Attempt, candidate, a.Amount)
	if err != nil {
		return Mismatch, err
	}
	proof, err := c.Inquiry(ctx, p)
	if err != nil {
		return Unconfirmed, err
	}
	return Reference(p, proof, requireVerified), nil
}

func CheckZibal(ctx context.Context, c ZibalVerifier, p zibal.Payment) (string, error) {
	v, e := c.Verify(ctx, p)
	if e != nil && v.VerifyResult == 201 {
		return "unknown", nil
	}
	if e != nil {
		return "", e
	}
	return Zibal(p, v), nil
}

// ZibalCandidate validates browser input only. A new reference still requires merchant inquiry.
func ZibalCandidate(form url.Values, attempt, saved string) (string, error) {
	if len(form["trackId"]) > 1 || len(form["orderId"]) > 1 {
		return "", ErrInvalidReturn
	}
	if order := form.Get("orderId"); order != "" && order != attempt {
		return "", ErrWrongReference
	}
	raw := form.Get("trackId")
	if raw == "" {
		return "", nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return "", ErrWrongReference
	}
	ref := strconv.FormatInt(n, 10)
	if saved != "" && saved != ref {
		return ref, ErrWrongReference
	}
	return ref, nil
}
