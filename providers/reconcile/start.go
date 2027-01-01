package reconcile

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"inshopa.ir/engine/core/orders"
	p "inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/digipay"
	"inshopa.ir/engine/providers/payping"
	"inshopa.ir/engine/providers/snapppay"
	"inshopa.ir/engine/providers/torobpay"
	"inshopa.ir/engine/providers/zarinpal"
	"inshopa.ir/engine/providers/zibal"
)

type Start struct {
	Attempt, Order, Callback, Phone string
	Amount, Shipping, BankOrder     int64
	Destination                     orders.Destination
}
type Line struct {
	Variant, Product, Name, Category, Brand string
	Price, Quantity                         int64
	Commission                              int
	ProductType                             int16
}

func (a Start) valid(lines []Line) bool {
	if len(lines) == 0 || a.Amount <= 0 || a.Shipping < 0 || a.Shipping > a.Amount {
		return false
	}
	left := a.Amount - a.Shipping
	for _, v := range lines {
		if v.Quantity <= 0 || v.Price < 0 || v.Price > left/v.Quantity {
			return false
		}
		left -= v.Price * v.Quantity
	}
	return left == 0
}
func (a Start) mobile() string {
	if strings.HasPrefix(a.Phone, "09") {
		return "+98" + a.Phone[1:]
	}
	return a.Phone
}
func (a Start) domestic() string {
	if strings.HasPrefix(a.Phone, "+98") {
		return "0" + a.Phone[3:]
	}
	return a.Phone
}
func startResult(ref, target string, err error) (p.StartResult, error) {
	switch {
	case errors.Is(err, bankipg.ErrNotStarted), errors.Is(err, zarinpal.ErrInput), errors.Is(err, zibal.ErrInput), errors.Is(err, digipay.ErrLogin), errors.Is(err, snapppay.ErrNotStarted), errors.Is(err, torobpay.ErrNotStarted):
		return p.StartResult{State: p.NotStarted}, nil
	case errors.Is(err, bankipg.ErrRejected), errors.Is(err, digipay.ErrRejected), errors.Is(err, snapppay.ErrRejected), errors.Is(err, torobpay.ErrRejected):
		return p.StartResult{State: p.Rejected}, nil
	case err != nil || ref == "":
		return p.StartResult{}, err
	}
	return p.StartResult{State: p.Started, Reference: ref, URL: target}, nil
}

type ZibalStarter interface {
	Request(context.Context, zibal.RequestInput) (zibal.RequestResult, error)
}

func (a Start) Zibal(ctx context.Context, c ZibalStarter, merchant string) (p.StartResult, error) {
	x, err := c.Request(ctx, zibal.RequestInput{Merchant: merchant, AmountIRR: a.Amount, CallbackURL: a.Callback, OrderID: a.Attempt})
	if err != nil {
		return startResult("", "", err)
	}
	if x.State == zibal.StateRejected {
		return p.StartResult{State: p.Rejected}, nil
	}
	if x.State != zibal.StatePending || x.TrackID <= 0 {
		return p.StartResult{}, nil
	}
	return startResult(strconv.FormatInt(x.TrackID, 10), "", nil)
}

type ZarinpalStarter interface {
	Request(context.Context, string, int64, string, string) (zarinpal.Result, error)
}

func (a Start) Zarinpal(ctx context.Context, c ZarinpalStarter, merchant string, sandbox bool) (p.StartResult, error) {
	v, err := c.Request(ctx, merchant, a.Amount, a.Callback, a.Attempt)
	if err != nil {
		return startResult("", "", err)
	}
	switch v.Code {
	case 100:
		if !zarinpal.New(sandbox).ValidAuthority(v.Authority) {
			return p.StartResult{}, zarinpal.ErrResponse
		}
		return startResult(v.Authority, "", nil)
	case -9, -10, -11, -12, -13, -14, -15, -16, -17, -18, -19, -40, -41:
		return p.StartResult{State: p.Rejected}, nil
	}
	return p.StartResult{}, nil
}

func (a Start) Payping(ctx context.Context, c *payping.Client, token string) (p.StartResult, error) {
	if !payping.ValidAmountIRR(a.Amount) || !payping.ValidToken(token) {
		return p.StartResult{State: p.NotStarted}, nil
	}
	ref, status, err := c.Request(ctx, token, a.Amount, a.Callback, a.Attempt, a.domestic(), a.Destination.FullName)
	switch status {
	case 400, 401, 403, 422:
		return p.StartResult{State: p.Rejected}, nil
	}
	return startResult(ref, "", err)
}

func (a Start) Snapp(ctx context.Context, c snapppay.Client, base string, cred snapppay.Credentials, lines []Line) (p.StartResult, error) {
	if !a.valid(lines) {
		return p.StartResult{State: p.NotStarted}, nil
	}
	cart := snapppay.Cart{ID: 1, Total: a.Amount, Shipping: a.Shipping}
	for i, v := range lines {
		cart.Items = append(cart.Items, snapppay.Item{ID: i + 1, Amount: v.Price, Count: v.Quantity, Name: v.Name, Category: v.Category, Commission: v.Commission})
	}
	s, err := c.Login(ctx, base, cred)
	if err != nil {
		return p.StartResult{State: p.NotStarted}, nil
	}
	return startResult(s.Start(ctx, snapppay.Purchase{Amount: a.Amount, Mobile: a.mobile(), ReturnURL: a.Callback, TransactionID: snapppay.TransactionID(a.Attempt), Methods: []string{"INSTALLMENT"}, Carts: []snapppay.Cart{cart}}))
}

func (a Start) Torob(ctx context.Context, c torobpay.Client, cred torobpay.Credentials, lines []Line) (p.StartResult, error) {
	origin, err := url.Parse(a.Callback)
	if err != nil || origin.Host == "" || origin.Scheme != "https" || !a.valid(lines) {
		return p.StartResult{State: p.NotStarted}, nil
	}
	cart := torobpay.Cart{ID: a.Order, Total: a.Amount, Shipping: a.Shipping, ShippingIncluded: a.Shipping > 0}
	for _, v := range lines {
		cart.Items = append(cart.Items, torobpay.Item{ID: v.Variant, ProductID: v.Product, Name: v.Name, Count: v.Quantity, Amount: v.Price, PageURL: origin.Scheme + "://" + origin.Host + "/products/" + v.Product})
	}
	d := a.Destination
	return startResult(c.Start(ctx, cred, torobpay.Purchase{Amount: a.Amount, TransactionID: a.Attempt, Method: "INSTALLMENT", ReturnURL: a.Callback, CartList: []torobpay.Cart{cart}, Mobile: a.mobile(), RegisteredPhone: a.mobile(), Name: d.FullName, Province: d.ProvinceID, City: d.CityID, Address: d.Address, PostalCode: d.PostalCode}))
}

func (a Start) Digi(ctx context.Context, c digipay.Client, cred digipay.Credentials, lines []Line) (p.StartResult, error) {
	u, err := url.Parse(a.Callback)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || !mobile.MatchString(a.domestic()) || !a.valid(lines) {
		return p.StartResult{State: p.NotStarted}, nil
	}
	items := make([]digipay.Item, 0, len(lines))
	for _, v := range lines {
		items = append(items, digipay.Item{ProductCode: v.Variant, Brand: v.Brand, ProductType: v.ProductType, Count: v.Quantity})
	}
	t, err := c.Request(ctx, cred, a.Attempt, a.Amount, a.domestic(), a.Callback, items)
	return startResult(t.Ticket, t.RedirectURL, err)
}

type BankCredentials struct {
	Merchant string
	Sadad    bankipg.SadadCredential
	IranKish bankipg.IranKishCredential
	Mellat   bankipg.MellatCredential
	Dorsa    bankipg.DorsaCredential
}

func (a Start) Bank(ctx context.Context, c bankipg.Client, provider string, g BankCredentials) (p.StartResult, error) {
	order, err := BankInstruction(a.BankOrder, a.Amount, a.Callback)
	if err != nil {
		return p.StartResult{State: p.NotStarted}, nil
	}
	var ref string
	switch provider {
	case "parsian":
		ref, err = c.ParsianRequest(ctx, g.Merchant, order)
	case "sadad":
		ref, err = c.SadadRequest(ctx, g.Sadad, order)
	case "pasargad":
		ref, err = c.DorsaRequest(ctx, g.Dorsa, order, a.domestic())
	case "irankish":
		ref, err = c.IranKishRequest(ctx, g.IranKish, order)
	case "behpardakht":
		ref, err = c.MellatRequest(ctx, g.Mellat, order)
	default:
		return p.StartResult{State: p.NotStarted}, nil
	}
	return startResult(ref, "", err)
}

// Redirect reconstructs a destination from persisted evidence, never callback fields.
func Redirect(mode, ref, target string, dorsa bankipg.DorsaCredential) (string, map[string]string) {
	switch mode {
	case "digipay":
		if digipay.ValidRedirect(target) {
			return target, nil
		}
	case "torobpay":
		if torobpay.ValidRedirect(target) {
			return target, nil
		}
	case "snapppay", "snapppay_stage":
		if snapppay.ValidRedirect(target) {
			return target, nil
		}
	case "behpardakht":
		if bankipg.ValidMellatToken(ref) {
			return bankipg.MellatStartURL, map[string]string{"RefId": ref}
		}
	case "irankish":
		if bankipg.ValidIranKishToken(ref) {
			return bankipg.IranKishStartURL, map[string]string{"tokenIdentity": ref}
		}
	case "pasargad":
		return dorsa.RedirectURL(ref), nil
	case "parsian", "sadad":
		return bankipg.RedirectURL(mode, ref), nil
	case "payping":
		if payping.ValidCode(ref) {
			return payping.StartURL(ref), nil
		}
	case "zarinpal", "zarinpal_sandbox":
		if dest, err := zarinpal.New(mode == "zarinpal_sandbox").RedirectURL(ref); err == nil {
			return dest, nil
		}
	case "zibal", "zibal_sandbox":
		if n, err := strconv.ParseInt(ref, 10, 64); err == nil && strconv.FormatInt(n, 10) == ref {
			dest, _ := zibal.PaymentURL(n)
			return dest, nil
		}
	}
	return "", nil
}
