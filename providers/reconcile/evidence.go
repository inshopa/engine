// Package reconcile binds provider evidence to the persisted payment attempt.
// Hosts own credentials, transports, transaction boundaries and UI errors.
package reconcile

import (
	"context"
	"strconv"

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
	case zibal.StateFailed:
		if v.TrackID == p.TrackID {
			return "failed"
		}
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
func Payping(ctx context.Context, c PaypingClient, token, code, attempt string, amount, receipt int64) (string, error) {
	if receipt == 0 {
		v, e := c.Report(ctx, token, code)
		if e != nil || v.Code != code || v.ClientRefID != attempt || v.Amount != amount || v.Status == nil {
			return "pending", e
		}
		switch *v.Status {
		case 10, 30:
			return "failed", nil
		case 15, 25:
			return "success", nil
		case 5:
			receipt, e = strconv.ParseInt(v.RefID, 10, 64)
			if e != nil {
				return "pending", nil
			}
		default:
			return "pending", nil
		}
	}
	if receipt <= 0 {
		return "pending", nil
	}
	y, e := c.Verify(ctx, token, code, receipt, amount)
	if e == nil && y.ClientRefID == attempt && y.Code == code && y.Amount == amount/10 && y.PaymentRefID == receipt {
		return "success", nil
	}
	return "pending", e
}
