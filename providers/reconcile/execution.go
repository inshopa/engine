package reconcile

import (
	"context"
	"errors"
	"inshopa.ir/engine/core/orders"
	p "inshopa.ir/engine/core/payments"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/digipay"
	"inshopa.ir/engine/providers/payping"
	"inshopa.ir/engine/providers/snapppay"
	"inshopa.ir/engine/providers/torobpay"
	"inshopa.ir/engine/providers/zarinpal"
	"inshopa.ir/engine/providers/zibal"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Account is the host-approved version bound to the attempt. Never populate
// this from buyer input or replace it with a shop's current gateway.
type Account struct {
	Mode p.Mode
	BankCredentials
	Snapp     snapppay.Credentials
	SnappBase string
	Torob     torobpay.Credentials
	Digi      digipay.Credentials
	BotKey    string
}

var ErrConfiguration = errors.New("invalid payment account or mode")
var mobile = regexp.MustCompile("^09[0-9]{9}$")

func (g Account) Valid() bool {
	m, ok := p.ResolveMode(g.Mode.Provider, g.Mode.Test, false)
	if !ok || m != g.Mode {
		return false
	}
	switch m.Provider {
	case "zibal":
		return zibal.ValidMerchant(g.Merchant, m.Test)
	case "zarinpal":
		return zarinpal.ValidMerchant(g.Merchant)
	case "payping":
		return payping.ValidToken(g.Merchant)
	case "parsian":
		return strings.TrimSpace(g.Merchant) != ""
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
	case "torobpay":
		return g.Torob.Valid()
	case "snapppay":
		if m.Test {
			return g.Snapp.Valid() && snapppay.Base("", g.SnappBase, true) != ""
		}
		return g.Snapp.Valid() && snapppay.ServiceURL(g.SnappBase) != ""
	case "bale":
		return len(g.BotKey) >= 32
	case "saman":
		return m.Test
	}
	return false
}

type Clients struct {
	Zibal interface {
		ZibalStarter
		ZibalVerifier
	}
	Zarinpal interface {
		ZarinpalStarter
		ZarinpalClient
	}
	Payping *payping.Client
	Bank    bankipg.Client
	Snapp   snapppay.Client
	Torob   torobpay.Client
	Digi    digipay.Client
}

// Connect uses the saved mode for endpoint selection. The host can inject
// transports or its own managed clients without changing provider decisions.
func (g Account) Connect(t http.RoundTripper) (Clients, func(), error) {
	close := func() {}
	if !g.Valid() {
		return Clients{}, close, ErrConfiguration
	}
	c := Clients{Payping: &payping.Client{Transport: t}, Bank: bankipg.Client{Transport: t}, Snapp: snapppay.Client{Transport: t}, Torob: torobpay.Client{Transport: t}, Digi: digipay.Client{Transport: t}}
	switch g.Mode.Provider {
	case "zibal":
		z, err := zibal.New(zibal.Config{Transport: t, Sandbox: g.Mode.Test})
		if err != nil {
			return Clients{}, close, err
		}
		c.Zibal = z
		close = z.CloseIdleConnections
	case "zarinpal":
		c.Zarinpal = zarinpal.NewWithTransport(g.Mode.Test, t)
	}
	return c, close, nil
}

// Execution supplies the provider operations for PaymentWork.Execute.
// LoadBasket reads the immutable purchase only after the initiation claim.
type Execution struct {
	// Open resolves this attempt's encrypted configuration only when work is due.
	// No network purchases may be made here. Resources are released after the call.
	Open       func(*Execution) (func(), error)
	Shop       string
	Account    Account
	Clients    Clients
	Attempt    Callback
	Order, URL string
	LoadBasket func(category string) (Basket, error)
	Receipts   Receipts
}
type Basket struct {
	Phone       string
	Destination orders.Destination
	Shipping    int64
	Lines       []Line
}
type Receipts struct {
	Tracking          []string
	Candidates        []url.Values
	Save              func(int64) error
	Reject            func(string) error
	SnappOK           bool
	Payping           int64
	candidatesPayping []int64
	RememberPayping   func(int64) ([]int64, error)
	ForgetPayping     func(int64) error
}

func (x Execution) submit(ctx context.Context) (p.StartResult, error) {
	no := p.StartResult{State: p.NotStarted}
	g, c, a := x.Account, x.Clients, x.Attempt
	if !g.Valid() || g.Mode.Name != a.Mode || a.Attempt == "" || x.Order == "" || a.Amount <= 0 || !AcceptsAmount(a.Mode, a.Amount) {
		return no, nil
	}
	u, err := url.Parse(x.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return no, nil
	}
	in := Start{Attempt: a.Attempt, Order: x.Order, Callback: x.URL, Amount: a.Amount, BankOrder: a.BankOrder}
	var lines []Line
	if p.NeedsBasket(g.Mode.Provider) {
		if x.LoadBasket == nil {
			return no, nil
		}
		q, e := x.LoadBasket(g.Snapp.Category)
		if e != nil {
			return no, nil
		}
		in.Phone, in.Destination, in.Shipping, lines = q.Phone, q.Destination, q.Shipping, q.Lines
		if !in.valid(lines) {
			return no, nil
		}
	}
	switch g.Mode.Provider {
	case "zibal":
		if c.Zibal != nil {
			return in.Zibal(ctx, c.Zibal, g.Merchant)
		}
	case "zarinpal":
		if c.Zarinpal != nil {
			return in.Zarinpal(ctx, c.Zarinpal, g.Merchant, g.Mode.Test)
		}
	case "payping":
		if c.Payping != nil {
			return in.Payping(ctx, c.Payping, g.Merchant)
		}
	case "snapppay":
		return in.Snapp(ctx, c.Snapp, g.SnappBase, g.Snapp, lines)
	case "torobpay":
		return in.Torob(ctx, c.Torob, g.Torob, lines)
	case "digipay":
		return in.Digi(ctx, c.Digi, g.Digi, lines)
	case "saman":
		return p.StartResult{State: p.Started, Reference: "mock-" + a.Attempt}, nil
	default:
		if p.IsBank(a.Mode) {
			return in.Bank(ctx, c.Bank, a.Mode, g.BankCredentials)
		}
	}
	return no, nil
}

func (x Execution) check(ctx context.Context) (p.Evidence, error) {
	a, g, c, r := x.Attempt, x.Account, x.Clients, x.Receipts
	v := p.Evidence{ShopID: x.Shop, OrderID: x.Order, AttemptID: a.Attempt, Reference: a.Reference, Amount: a.Amount, Outcome: "pending"}
	if !g.Valid() || a.Mode != g.Mode.Name || a.Attempt == "" || a.Amount <= 0 {
		return v, ErrConfiguration
	}
	if a.Status == "verified" || a.Status == "initiating" || a.Status == "failed" && !a.Work(false).CanRecheck() {
		return v, nil
	}
	if a.Reference == "" && a.Mode != "digipay" {
		return v, nil
	}
	var err error
	switch g.Mode.Provider {
	case "zibal":
		if c.Zibal == nil {
			return v, ErrConfiguration
		}
		v.Outcome, err = a.VerifyZibal(ctx, c.Zibal, g.Merchant)
	case "zarinpal":
		if c.Zarinpal == nil {
			return v, ErrConfiguration
		}
		v.Outcome, err = Zarinpal(ctx, c.Zarinpal, g.Merchant, a.Reference, a.Amount)
	case "payping":
		if c.Payping == nil {
			return v, ErrConfiguration
		}
		v.Outcome, err = Payping(ctx, c.Payping, g.Merchant, a.Reference, a.Attempt, a.Amount, r.candidatesPayping, r.ForgetPayping)
		var storage *receiptError
		if errors.As(err, &storage) {
			return v, storage.error
		}
	case "snapppay":
		v.Outcome, err = CheckSnapp(ctx, c.Snapp, g.SnappBase, g.Snapp, a.Reference, a.Attempt, r.SnappOK, a.Status == "failed")
	case "torobpay":
		v.Outcome, err = CheckTorob(ctx, c.Torob, g.Torob, a.Reference, a.Amount, a.Status == "failed")
	case "digipay":
		codes := append([]string(nil), r.Tracking...)
		for _, candidate := range r.Candidates {
			code, ok := DigiTracking(candidate, a.Attempt, a.Amount)
			if !ok {
				continue
			}
			codes = append(codes, code)
		}
		seen := map[string]bool{}
		for _, code := range codes {
			if seen[code] || !digipay.ValidTracking(code) {
				continue
			}
			seen[code] = true
			verified, e := CheckDigi(ctx, c.Digi, g.Digi, a.Attempt, code, a.Amount)
			if e != nil {
				err = e
				continue
			}
			if verified {
				v.Reference, v.Outcome = code, "success"
				return v, nil
			}
			if r.Reject != nil {
				if e := r.Reject(code); e != nil {
					return v, e
				}
			}
		}
	case "bale", "saman":
	default:
		instruction, e := BankInstruction(a.BankOrder, a.Amount, x.URL)
		if e != nil {
			return v, e
		}
		check := BankCheck{Payment: instruction, Mode: a.Mode, Reference: a.Reference, Receipt: a.Receipt, Candidates: r.Candidates, Save: r.Save, Reject: r.Reject}
		v.Outcome, err = check.Check(ctx, c.Bank, g.BankCredentials)
	}
	if err != nil && (a.Mode != "behpardakht" || a.Receipt > 0) {
		return v, &ProviderError{err}
	}
	return v, err
}

// ProviderError separates retryable provider failures from storage errors.
type ProviderError struct{ error }

func (e *ProviderError) Unwrap() error { return e.error }

func SnappSuccess(v url.Values, id string, amount int64) bool {
	return snapppay.ValidReturn(v, id, amount) && v.Get("state") == "OK"
}

// Execute runs the phases supplied by the host. A split queue can supply
// Claim and Save on one job, Apply on another.
func (x Execution) Execute(ctx context.Context, c p.Cycle) (bool, error) {
	// These attempts wait for an authenticated bot or explicit local receipt.
	if x.Attempt.Status == "pending" {
		switch x.Attempt.Mode {
		case "mock", "bale", "bale_test":
			return true, nil
		}
	}
	r := x.Receipts
	if c.Claim != nil {
		c.Submit = func() (p.StartResult, error) {
			if x.Open != nil {
				closeClient, e := x.Open(&x)
				if closeClient != nil {
					defer closeClient()
				}
				if e != nil {
					return p.StartResult{State: p.NotStarted}, nil
				}
			}
			return x.submit(ctx)
		}
	}
	if c.Apply != nil {
		c.Check = func(string) (p.Evidence, error) {
			// Persist before opening credentials. A temporary decryption error
			// must not consume the only callback for this payment.
			a := x.Attempt
			if a.Mode == "payping" && a.Reference != "" && a.Status != "verified" {
				if r.RememberPayping != nil {
					ids, e := r.RememberPayping(r.Payping)
					if e != nil {
						return p.Evidence{}, e
					}
					x.Receipts.candidatesPayping = ids
				} else if r.Payping > 0 {
					x.Receipts.candidatesPayping = []int64{r.Payping}
				}
			}
			if x.Open != nil {
				closeClient, e := x.Open(&x)
				if closeClient != nil {
					defer closeClient()
				}
				if e != nil {
					return p.Evidence{}, e
				}
			}
			return x.check(ctx)
		}
	}
	has := len(r.Candidates) > 0 || len(r.Tracking) > 0 || r.SnappOK || r.Payping > 0
	return x.Attempt.Work(has).Execute(c)
}
