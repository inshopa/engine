package reconcile

import (
	"context"
	"errors"
	"net/url"

	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/digipay"
	"inshopa.ir/engine/providers/snapppay"
	"inshopa.ir/engine/providers/torobpay"
)

// BankCheck is bound to the original attempt. Save must commit independently
// of settlement. A retry resumes with Receipt and never verifies it again.
type BankCheck struct {
	Payment         bankipg.Payment
	Mode, Reference string
	Receipt         int64
	Candidates      []url.Values
	Save            func(int64) error
	Reject          func(string) error
}

func (b BankCheck) Check(ctx context.Context, c bankipg.Client, g BankCredentials) (string, error) {
	p := b.Payment
	if b.Reference == "" || p.OrderID <= 0 || p.Amount <= 0 {
		return "", ErrWrongReference
	}
	var ok bool
	var err error
	switch b.Mode {
	case "parsian":
		ok, err = c.ParsianVerify(ctx, g.Merchant, b.Reference, p)
	case "sadad":
		ok, err = c.SadadVerify(ctx, g.Sadad, b.Reference, p)
	case "pasargad":
		return c.DorsaOutcome(ctx, g.Dorsa, p, b.Reference)
	case "irankish":
		return c.IranKishOutcome(ctx, g.IranKish, p, b.Reference)
	case "behpardakht":
		if b.Receipt == 0 {
			var uncertain error
			for _, candidate := range b.Candidates {
				n, valid := MellatReceipt(candidate, p.OrderID, b.Reference, 0)
				if !valid {
					continue
				}
				confirmed, e := c.MellatVerify(ctx, g.Mellat, p.OrderID, n)
				if e != nil {
					if ctx.Err() != nil {
						return "", ctx.Err()
					}
					uncertain = errors.Join(uncertain, e)
					continue
				}
				if !confirmed {
					if b.Reject != nil {
						if err := b.Reject(b.Reference + ":" + candidate.Get("SaleReferenceId")); err != nil {
							return "", err
						}
					}
					continue
				}
				if b.Save == nil {
					return "", errors.New("missing receipt store")
				}
				if err := b.Save(n); err != nil {
					return "", err
				}
				b.Receipt = n
				break
			}
			if b.Receipt == 0 {
				if uncertain != nil {
					return "", uncertain
				}
				if len(b.Candidates) > 0 {
					return "", ErrInvalidReturn
				}
				return "pending", nil
			}
		}
		ok, err = c.MellatSettle(ctx, g.Mellat, p.OrderID, b.Receipt)
	default:
		return "", ErrInvalidReturn
	}
	if err != nil {
		return "", err
	}
	if ok {
		return "success", nil
	}
	return "pending", nil
}

func CheckSnapp(ctx context.Context, c snapppay.Client, base string, cred snapppay.Credentials, ref, attempt string, validReturn, late bool) (string, error) {
	s, e := c.Login(ctx, base, cred)
	if e != nil {
		return "", e
	}
	return s.Outcome(ctx, ref, snapppay.TransactionID(attempt), validReturn && !late, late)
}
func CheckTorob(ctx context.Context, c torobpay.Client, cred torobpay.Credentials, ref string, amount int64, late bool) (string, error) {
	return c.Outcome(ctx, cred, ref, amount, late)
}

// A rejected candidate is terminal only for this code, never for the order.
func CheckDigi(ctx context.Context, c digipay.Client, cred digipay.Credentials, attempt, code string, amount int64) (bool, error) {
	err := c.Verify(ctx, cred, attempt, code, amount)
	if errors.Is(err, digipay.ErrRejected) {
		return false, nil
	}
	return err == nil, err
}
