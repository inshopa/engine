package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"inshopa.ir/engine/core/orders"
	"inshopa.ir/engine/providers/bankipg"
	"inshopa.ir/engine/providers/digipay"
	"inshopa.ir/engine/providers/payping"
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

func (g Gateway) valid(name string) bool {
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
		return g.Snapp.Valid() && snapppay.ServiceURL(g.BaseURL) != ""
	case "torobpay":
		return g.Torob.Valid()
	case "zarinpal":
		return zarinpal.ValidMerchant(g.Merchant)
	case "payping":
		return payping.ValidToken(g.Merchant)
	case "zibal", "parsian":
		return g.Merchant != ""
	}
	return false
}

type operation struct {
	Shop, Provider, Attempt, Order, Operation, OperationID, Reference, Callback string
	Amount                                                                      int64
	Return                                                                      url.Values
	Quote                                                                       orders.Quote `json:"-"`
	BankOrder                                                                   int64        `json:"-"`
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
func (g Gateway) call(ctx context.Context, a operation) (result, error) {
	if g.Endpoint != "" {
		return g.custom(ctx, a)
	}
	start := a.Operation == "start"
	q := a.Quote
	ref := a.Reference
	out := result{Reference: ref, Outcome: "pending", Amount: a.Amount}
	phone := "0" + strings.TrimPrefix(q.Phone, "+98")
	var err error
	switch a.Provider {
	case "zibal":
		c, e := zibal.New(zibal.Config{Sandbox: g.Sandbox})
		if e != nil {
			return out, e
		}
		defer c.CloseIdleConnections()
		if start {
			x, e := c.Request(ctx, zibal.RequestInput{Merchant: g.Merchant, AmountIRR: a.Amount, CallbackURL: a.Callback, OrderID: a.Attempt})
			if e != nil {
				return out, e
			}
			if x.State == zibal.StateRejected {
				return result{Outcome: "rejected"}, nil
			}
			if x.State != zibal.StatePending || x.TrackID <= 0 {
				return out, invalid
			}
			out.Reference = strconv.FormatInt(x.TrackID, 10)
			out.URL, err = zibal.PaymentURL(x.TrackID)
		} else {
			n, e := strconv.ParseInt(ref, 10, 64)
			if e != nil {
				return out, e
			}
			x, e := c.Verify(ctx, zibal.Payment{Merchant: g.Merchant, AmountIRR: a.Amount, TrackID: n, OrderID: a.Attempt})
			if e != nil {
				return out, e
			}
			switch x.State {
			case zibal.StateVerified:
				if x.TrackID != n || x.AmountIRR != a.Amount || x.OrderID != a.Attempt || !x.StatusKnown || x.Status != 1 {
					return out, invalid
				}
				out.Outcome = "success"
			case zibal.StateFailed:
				if x.TrackID != n {
					return out, invalid
				}
				out.Outcome = "failed"
			}
		}
	case "zarinpal":
		c := zarinpal.New(g.Sandbox)
		if start {
			x, e := c.Request(ctx, g.Merchant, a.Amount, a.Callback, a.Attempt)
			if e != nil || x.Code != 100 {
				return out, invalid
			}
			out.Reference = x.Authority
			out.URL, err = c.RedirectURL(x.Authority)
		} else {
			x, e := c.Inquiry(ctx, g.Merchant, ref)
			if e != nil || x.Code != 100 {
				return out, invalid
			}
			switch x.Status {
			case "FAILED", "REVERSED":
				out.Outcome = "failed"
			case "PAID", "VERIFIED":
				y, e := c.Verify(ctx, g.Merchant, ref, a.Amount)
				if e != nil {
					return out, e
				}
				if y.Code == 100 && y.ReferenceID > 0 || y.Code == 101 && (y.ReferenceID > 0 || x.Status == "VERIFIED") {
					out.Outcome = "success"
				}
			}
		}
	case "payping":
		c := payping.Client{}
		if start {
			out.Reference, _, err = c.Request(ctx, g.Merchant, a.Amount, a.Callback, a.Attempt, phone, q.Destination.FullName)
			out.URL = payping.StartURL(out.Reference)
		} else {
			x, e := c.Report(ctx, g.Merchant, ref)
			if e != nil || x.Code != ref || x.ClientRefID != a.Attempt || x.Amount != a.Amount || x.Status == nil {
				return out, invalid
			}
			switch *x.Status {
			case 10, 30:
				out.Outcome = "failed"
			case 15, 25:
				out.Outcome = "success"
			case 5:
				n, e := strconv.ParseInt(x.RefID, 10, 64)
				if e != nil || n <= 0 {
					return out, invalid
				}
				y, e := c.Verify(ctx, g.Merchant, ref, n, a.Amount)
				if e == nil && y.ClientRefID == a.Attempt && y.Code == ref && y.Amount == a.Amount/10 && y.PaymentRefID == n {
					out.Outcome = "success"
				}
			}
		}
	case "snapppay":
		s, e := (snapppay.Client{}).Login(ctx, snapppay.ServiceURL(g.BaseURL), g.Snapp)
		if e != nil {
			return out, e
		}
		txn := "S" + strings.ReplaceAll(a.Attempt, "-", "")
		if start {
			offer, e := s.Eligible(ctx, a.Amount)
			if e != nil {
				return out, e
			}
			if !offer.Eligible {
				return result{Outcome: "rejected"}, nil
			}
			cart := snapppay.Cart{ID: 1, Total: q.Total, Shipping: q.Shipping}
			for i, item := range q.Items {
				cart.Items = append(cart.Items, snapppay.Item{ID: i + 1, Amount: item.UnitPrice, Count: item.Quantity, Name: item.Title, Category: g.Snapp.Category})
			}
			out.Reference, out.URL, err = s.Start(ctx, snapppay.Purchase{Amount: a.Amount, Mobile: q.Phone, ReturnURL: a.Callback, TransactionID: txn, Methods: []string{"INSTALLMENT"}, Carts: []snapppay.Cart{cart}})
		} else {
			valid := a.Return.Get("transactionId") == txn && a.Return.Get("amount") == fmt.Sprint(a.Amount) && a.Return.Get("state") == "OK"
			out.Outcome, err = s.Outcome(ctx, ref, txn, valid)
		}
	case "torobpay":
		c := torobpay.Client{}
		if start {
			cart := torobpay.Cart{ID: a.Order, Total: q.Total, Shipping: q.Shipping, ShippingIncluded: q.Shipping > 0}
			origin, _, _ := strings.Cut(a.Callback, "/return/")
			origin, _, _ = strings.Cut(origin, "/payments/engine/")
			for _, x := range q.Items {
				cart.Items = append(cart.Items, torobpay.Item{ID: x.VariantID, ProductID: x.ProductID, Name: x.Title, Count: x.Quantity, Amount: x.UnitPrice, PageURL: origin + "/products/" + x.ProductID})
			}
			d := q.Destination
			out.Reference, out.URL, err = c.Start(ctx, g.Torob, torobpay.Purchase{Amount: a.Amount, TransactionID: a.Attempt, Method: "INSTALLMENT", ReturnURL: a.Callback, CartList: []torobpay.Cart{cart}, Mobile: q.Phone, RegisteredPhone: q.Phone, Name: d.FullName, Province: d.ProvinceID, City: d.CityID, Address: d.Address, PostalCode: d.PostalCode})
		} else {
			out.Outcome, err = c.Outcome(ctx, g.Torob, ref, a.Amount)
		}
	case "digipay":
		c := digipay.Client{}
		if start {
			var items []digipay.Item
			for _, x := range q.Items {
				items = append(items, digipay.Item{ProductCode: x.VariantID, Count: x.Quantity})
			}
			t, e := c.Request(ctx, g.Digi, a.Attempt, a.Amount, phone, a.Callback, items)
			if e != nil {
				return out, e
			}
			out.Reference, out.URL = t.Ticket, t.RedirectURL
		} else {
			f := a.Return
			code := f.Get("trackingCode")
			if f.Get("result") == "SUCCESS" && f.Get("providerId") == a.Attempt && f.Get("amount") == fmt.Sprint(a.Amount) && f.Get("type") == "13" && digipay.ValidTracking(code) {
				err = c.Verify(ctx, g.Digi, a.Attempt, code, a.Amount)
				if err == nil {
					out.Outcome = "success"
				}
			}
		}
	case "bale": // Finality is supplied by the authenticated seller bot.
	case "saman":
		out.Reference = "mock-" + a.Attempt
	default:
		return g.bank(ctx, a, phone)
	}
	return out, err
}

func (g Gateway) bank(ctx context.Context, a operation, phone string) (result, error) {
	c := bankipg.Client{}
	p := bankipg.Payment{OrderID: a.BankOrder, Amount: a.Amount, Callback: a.Callback}
	out := result{Reference: a.Reference, Amount: a.Amount, Outcome: "pending"}
	var err error
	if a.Operation == "start" {
		switch a.Provider {
		case "parsian":
			out.Reference, err = c.ParsianRequest(ctx, g.Merchant, p)
		case "sadad":
			out.Reference, err = c.SadadRequest(ctx, g.Sadad, p)
		case "pasargad":
			out.Reference, err = c.DorsaRequest(ctx, g.Dorsa, p, phone)
			out.URL = g.Dorsa.RedirectURL(out.Reference)
		case "irankish":
			out.Reference, err = c.IranKishRequest(ctx, g.IranKish, p)
			out.URL = bankipg.IranKishStartURL
			out.Form = map[string]string{"tokenIdentity": out.Reference}
		case "behpardakht":
			out.Reference, err = c.MellatRequest(ctx, g.Mellat, p)
			out.URL = bankipg.MellatStartURL
			out.Form = map[string]string{"RefId": out.Reference}
		default:
			return out, invalid
		}
		if out.URL == "" {
			out.URL = bankipg.RedirectURL(a.Provider, out.Reference)
		}
		return out, err
	}
	var ok bool
	switch a.Provider {
	case "parsian":
		ok, err = c.ParsianVerify(ctx, g.Merchant, a.Reference, p)
	case "sadad":
		ok, err = c.SadadVerify(ctx, g.Sadad, a.Reference, p)
	case "pasargad":
		out.Outcome, err = c.DorsaOutcome(ctx, g.Dorsa, p, a.Reference)
	case "irankish":
		out.Outcome, err = c.IranKishOutcome(ctx, g.IranKish, p, a.Reference)
	case "behpardakht":
		f := a.Return
		n, e := strconv.ParseInt(f.Get("SaleReferenceId"), 10, 64)
		if e != nil || n <= 0 || f.Get("ResCode") != "0" || f.Get("SaleOrderId") != fmt.Sprint(p.OrderID) || f.Get("RefId") != a.Reference {
			return out, nil
		}
		ok, err = c.MellatVerify(ctx, g.Mellat, p.OrderID, n)
		if ok && err == nil {
			ok, err = c.MellatSettle(ctx, g.Mellat, p.OrderID, n)
		}
	default:
		return out, invalid
	}
	if ok && err == nil {
		out.Outcome = "success"
	}
	return out, err
}

func (g Gateway) exchange(ctx context.Context, in, out any) error {
	data, e := json.Marshal(in)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", g.Endpoint, bytes.NewReader(data))
	if e != nil {
		return e
	}
	t := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Engine-Time", t)
	req.Header.Set("X-Engine-Signature", mac(g.Secret, t+"."+string(data)))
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
