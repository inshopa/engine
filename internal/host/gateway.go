package host

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"inshopa.ir/engine/commercepg"
	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/digipay"
	"inshopa.ir/engine/providers/payping"
	"inshopa.ir/engine/providers/reconcile"
	"inshopa.ir/engine/providers/snapppay"
	"inshopa.ir/engine/providers/torobpay"
	"inshopa.ir/engine/providers/zarinpal"
	"inshopa.ir/engine/providers/zibal"
)

// Each gateway is configured on the trusted server, never by checkout input.
type Gateway struct {
	Merchant, BaseURL, Endpoint, Secret string
	Sandbox, Inquiry, Refund, Cancel    bool
	Dorsa                               bankipg.DorsaCredential
	Mellat                              bankipg.MellatCredential
	IranKish                            bankipg.IranKishCredential
	Sadad                               bankipg.SadadCredential
	Snapp                               snapppay.Credentials
	Torob                               torobpay.Credentials
	Digi                                digipay.Credentials
}

func (g Gateway) snappBase() string {
	if g.Sandbox {
		return snapppay.Base("", g.BaseURL, true)
	}
	return snapppay.ServiceURL(g.BaseURL)
}

// An older custom integration may collide with a subsequently reserved provider name.
// Only an existing attempt with an exact configuration fingerprint can select it.
func (g Gateway) validHistorical(name string) bool {
	if g.Endpoint != "" {
		return trusted(g.Endpoint) && len(g.Secret) >= 32
	}
	return g.valid(name)
}
func (g Gateway) valid(name string) bool {
	if _, ok := payments.ResolveMode(name, g.Sandbox, g.Endpoint != ""); !ok {
		return false
	}
	switch name {
	case "saman":
		return g.Sandbox && g.Endpoint == ""
	case "bale":
		return len(g.Secret) >= 32 && g.Endpoint == ""
	}
	if g.Endpoint != "" {
		return trusted(g.Endpoint) && len(g.Secret) >= 32
	}
	switch name {
	case "irankish":
		return g.IranKish.Valid()
	case "behpardakht":
		return g.Mellat.Valid()
	case "sadad":
		return g.Sadad.Valid()
	case "pasargad":
		return g.Dorsa.Valid()
	case "digipay":
		return g.Digi.Valid()
	case "snapppay":
		return g.Snapp.Valid() && g.snappBase() != ""
	case "torobpay":
		return g.Torob.Valid()
	case "zarinpal":
		return zarinpal.ValidMerchant(g.Merchant)
	case "payping":
		return payping.ValidToken(g.Merchant)
	case "zibal":
		return zibal.ValidMerchant(g.Merchant, g.Sandbox)
	case "parsian":
		return g.Merchant != ""
	}
	return false
}

type operation struct {
	saveReceipt                                                                 func(int64) error
	reject                                                                      func(string) error
	Candidates                                                                  []url.Values `json:"-"`
	Scope, GatewayID                                                            string       `json:"-"`
	Shop, Provider, Attempt, Order, Operation, OperationID, Reference, Callback string
	Amount                                                                      int64
	Return                                                                      url.Values
	Basket                                                                      commercepg.Basket `json:"-"`
	InquiryOnly                                                                 bool              `json:"-"`
	BankOrder, MellatReceipt                                                    int64             `json:"-"`
}
type result struct {
	Reference, URL, Outcome, OperationID string
	Form                                 map[string]string
	Amount                               int64
}

func (g Gateway) custom(ctx context.Context, in operation) (result, error) {
	var out result
	if err := g.exchange(ctx, in, &out); err != nil {
		return out, err
	}
	if out.OperationID != in.OperationID || out.Amount != in.Amount || out.Reference == "" ||
		(in.Reference != "" && out.Reference != in.Reference) || out.URL != "" && !trusted(out.URL) {
		return result{}, invalid
	}
	return out, nil
}
func (g Gateway) start(ctx context.Context, a operation, transport http.RoundTripper) (payments.StartResult, error) {
	q := a.Basket
	in := reconcile.Start{Attempt: a.Attempt, Order: a.Order, Phone: q.Phone, Amount: a.Amount, BankOrder: a.BankOrder, Shipping: q.Shipping, Destination: q.Destination, Callback: a.Callback}
	switch a.Provider {
	case "zibal":
		c, e := zibal.New(zibal.Config{Transport: transport, Sandbox: g.Sandbox})
		if e != nil {
			return payments.StartResult{State: payments.NotStarted}, nil
		}
		defer c.CloseIdleConnections()
		return in.Zibal(ctx, c, g.Merchant)
	case "zarinpal":
		return in.Zarinpal(ctx, zarinpal.NewWithTransport(g.Sandbox, transport), g.Merchant, g.Sandbox)
	case "payping":
		return in.Payping(ctx, &payping.Client{Transport: transport}, g.Merchant)
	case "snapppay", "torobpay", "digipay":
		lines := q.Lines
		switch a.Provider {
		case "snapppay":
			return in.Snapp(ctx, snapppay.Client{Transport: transport}, g.snappBase(), g.Snapp, lines)
		case "torobpay":
			return in.Torob(ctx, torobpay.Client{Transport: transport}, g.Torob, lines)
		default:
			return in.Digi(ctx, digipay.Client{Transport: transport}, g.Digi, lines)
		}
	case "saman":
		return payments.StartResult{State: payments.Started, Reference: "mock-" + a.Attempt}, nil
	default:
		return in.Bank(ctx, bankipg.Client{Transport: transport}, a.Provider, reconcile.BankCredentials{Merchant: g.Merchant, Dorsa: g.Dorsa, Sadad: g.Sadad, IranKish: g.IranKish, Mellat: g.Mellat})
	}
}

func (g Gateway) call(ctx context.Context, a operation, transport http.RoundTripper) (result, error) {
	if g.Endpoint != "" {
		return g.custom(ctx, a)
	}
	ref := a.Reference
	out := result{Reference: ref, Outcome: "pending", Amount: a.Amount}
	var err error
	switch a.Provider {
	case "zibal":
		c, e := zibal.New(zibal.Config{Transport: transport, Sandbox: g.Sandbox})
		if e != nil {
			return out, e
		}
		defer c.CloseIdleConnections()
		expected, e := reconcile.ZibalInput(g.Merchant, a.Attempt, ref, a.Amount)
		if e != nil {
			return out, e
		}
		out.Outcome, err = reconcile.CheckZibal(ctx, c, expected)
	case "zarinpal":
		out.Outcome, err = reconcile.Zarinpal(ctx, zarinpal.NewWithTransport(g.Sandbox, transport), g.Merchant, ref, a.Amount)
	case "payping":
		receipt, e := reconcile.PaypingReceipt(a.Return, nil, ref)
		if e != nil {
			return out, e
		}
		out.Outcome, err = reconcile.Payping(ctx, payping.Client{Transport: transport}, g.Merchant, ref, a.Attempt, a.Amount, receipt)
	case "snapppay":
		valid := snapppay.ValidReturn(a.Return, a.Attempt, a.Amount) && a.Return.Get("state") == "OK"
		out.Outcome, err = reconcile.CheckSnapp(ctx, snapppay.Client{Transport: transport}, g.snappBase(), g.Snapp, ref, a.Attempt, valid, a.InquiryOnly)
	case "torobpay":
		out.Outcome, err = reconcile.CheckTorob(ctx, torobpay.Client{Transport: transport}, g.Torob, ref, a.Amount, a.InquiryOnly)
	case "digipay":
		for _, candidate := range a.Candidates {
			code, valid := reconcile.DigiTracking(candidate, a.Attempt, a.Amount)
			if !valid {
				continue
			}
			verified, e := reconcile.CheckDigi(ctx, digipay.Client{Transport: transport}, g.Digi, a.Attempt, code, a.Amount)
			if e != nil {
				err = e
				continue
			}
			if verified {
				out.Reference = code
				out.Outcome = "success"
				return out, nil
			}
			if a.reject != nil {
				if e := a.reject(code); e != nil {
					return out, e
				}
			}
		}
	case "bale", "saman":
	default:
		return g.bank(ctx, a, bankipg.Client{Transport: transport})
	}
	return out, err
}

func (g Gateway) bank(ctx context.Context, a operation, c bankipg.Client) (result, error) {
	p, bindErr := reconcile.BankInstruction(a.BankOrder, a.Amount, a.Callback)
	if bindErr != nil {
		return result{}, bindErr
	}
	out := result{Reference: a.Reference, Amount: a.Amount, Outcome: "pending"}
	check := reconcile.BankCheck{Payment: p, Mode: a.Provider, Reference: a.Reference, Receipt: a.MellatReceipt, Candidates: a.Candidates, Save: a.saveReceipt, Reject: a.reject}
	gbank := reconcile.BankCredentials{Merchant: g.Merchant, Sadad: g.Sadad, Dorsa: g.Dorsa, Mellat: g.Mellat, IranKish: g.IranKish}
	var err error
	out.Outcome, err = check.Check(ctx, c, gbank)
	return out, err
}

func (g Gateway) exchange(ctx context.Context, in, out any) error {
	return signedExchange(ctx, g.Endpoint, g.Secret, "", in, out)
}
func signedExchange(ctx context.Context, endpoint, secret, prefix string, in, out any) error {
	data, e := json.Marshal(in)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(data))
	if e != nil {
		return e
	}
	t := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Engine-Time", t)
	req.Header.Set("X-Engine-Signature", mac(secret, prefix+t+"."+string(data)))
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(out) != nil {
		return invalid
	}
	return nil
}
