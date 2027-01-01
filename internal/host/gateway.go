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

	"inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/digipay"

	"inshopa.ir/engine/providers/reconcile"
	"inshopa.ir/engine/providers/snapppay"
	"inshopa.ir/engine/providers/torobpay"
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
	if g.Endpoint != "" {
		_, ok := payments.ResolveMode(name, g.Sandbox, true)
		return ok && trusted(g.Endpoint) && len(g.Secret) >= 32
	}
	return g.account(name).Valid()
}

func (g Gateway) account(name string) reconcile.Account {
	mode, _ := payments.ResolveMode(name, g.Sandbox, false)
	return reconcile.Account{Mode: mode, BankCredentials: reconcile.BankCredentials{Merchant: g.Merchant, Dorsa: g.Dorsa, Sadad: g.Sadad, IranKish: g.IranKish, Mellat: g.Mellat}, Snapp: g.Snapp, SnappBase: g.snappBase(), Digi: g.Digi, Torob: g.Torob, BotKey: g.Secret}
}

type operation struct {
	Mode string `json:"-"`

	Candidates                                                                  []url.Values `json:"-"`
	Scope, GatewayID                                                            string       `json:"-"`
	Shop, Provider, Attempt, Order, Operation, OperationID, Reference, Callback string
	Amount                                                                      int64
	Return                                                                      url.Values

	BankOrder, MellatReceipt int64 `json:"-"`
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
