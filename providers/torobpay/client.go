// Package torobpay implements the seller's online installment gateway.
package torobpay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"inshopa.ir/engine/core/payments"
)

const base = "https://cpg.torobpay.com/api/online/"

var ErrNotStarted = errors.New("TorobPay purchase has not been issued")
var ErrRejected = errors.New("TorobPay rejected the request")
var errResponse = errors.New("invalid TorobPay response")

type Credentials struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Username     string `json:"username"`
	Password     string `json:"password"`
}

func (c Credentials) Valid() bool {
	for _, v := range []string{c.ClientID, c.ClientSecret, c.Username, c.Password} {
		if strings.TrimSpace(v) == "" || len(v) > 2048 {
			return false
		}
	}
	return true
}

type Item struct {
	ID        string  `json:"id"`
	ProductID string  `json:"product_id"`
	Name      string  `json:"name"`
	Count     int64   `json:"count"`
	Amount    int64   `json:"amount"`
	PageURL   string  `json:"page_url"`
	Category  *string `json:"category"`
}
type Cart struct {
	ID               string `json:"cartId"`
	Items            []Item `json:"cartItems"`
	Total            int64  `json:"totalAmount"`
	Shipping         int64  `json:"shippingAmount"`
	ShippingIncluded bool   `json:"isShipmentIncluded"`
	Tax              int64  `json:"taxAmount"`
	TaxIncluded      bool   `json:"isTaxIncluded"`
}
type Purchase struct {
	Amount          int64  `json:"amount"`
	Method          string `json:"paymentMethodTypeDto"`
	ReturnURL       string `json:"returnURL"`
	TransactionID   string `json:"transactionId"`
	CartList        []Cart `json:"cartList"`
	Discount        int64  `json:"discountAmount"`
	Mobile          string `json:"mobile"`
	RegisteredPhone string `json:"registration_phone_number"`
	Name            string `json:"customer_full_name"`
	Province        string `json:"province"`
	City            string `json:"city"`
	Address         string `json:"address"`
	PostalCode      string `json:"postalCode"`
}
type Client struct{ Transport http.RoundTripper }
type session struct {
	Client
	access string
}

func (c Client) send(r *http.Request, out any) error {
	h := http.Client{Timeout: 10 * time.Second, Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := h.Do(r)
	if err != nil {
		return errors.New("TorobPay unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("TorobPay HTTP request unsuccessful")
	}
	const limit = 128 << 10
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) > limit || json.Unmarshal(b, out) != nil {
		return errResponse
	}
	return nil
}
func (c Client) login(ctx context.Context, cred Credentials) (session, error) {
	form := url.Values{"grant_type": {"password"}, "scope": {"online-merchant"}, "username": {cred.Username}, "password": {cred.Password}}
	r, e := http.NewRequestWithContext(ctx, http.MethodPost, base+"v1/oauth/token", strings.NewReader(form.Encode()))
	if e != nil {
		return session{}, e
	}
	r.SetBasicAuth(cred.ClientID, cred.ClientSecret)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var reply struct {
		Access string `json:"access_token"`
	}
	if e = c.send(r, &reply); e != nil {
		return session{}, e
	}
	if reply.Access == "" {
		return session{}, errResponse
	}
	return session{c, reply.Access}, nil
}

type result struct {
	Eligible                             *bool
	PaymentToken, PaymentPageURL, Status string
	Amount                               json.Number
}

func (s session) call(ctx context.Context, path string, query url.Values, in any) (result, error) {
	method := http.MethodGet
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return result{}, err
		}
		body = bytes.NewReader(b)
		method = http.MethodPost
	}
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	r, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return result{}, err
	}
	r.Header.Set("Authorization", "Bearer "+s.access)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	var reply struct {
		Successful *bool
		Response   result
	}
	if err = s.send(r, &reply); err != nil {
		return result{}, err
	}
	if reply.Successful == nil {
		return result{}, errResponse
	}
	if !*reply.Successful {
		return result{}, ErrRejected
	}
	return reply.Response, nil
}
func ValidRedirect(target string) bool {
	u, e := url.ParseRequestURI(target)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || strings.ContainsAny(target, "\\\r\n\t ") {
		return false
	}
	host := strings.ToLower(u.Host)
	return host == "torobpay.com" || strings.HasSuffix(host, ".torobpay.com")
}
func (c Client) Start(ctx context.Context, cred Credentials, p Purchase) (token, target string, err error) {
	s, e := c.login(ctx, cred)
	if e != nil {
		return "", "", errors.Join(ErrNotStarted, e)
	}
	eligible, e := s.call(ctx, "offer/v1/eligible", url.Values{"amount": {strconv.FormatInt(p.Amount, 10)}}, nil)
	if e != nil {
		return "", "", errors.Join(ErrNotStarted, e)
	}
	if eligible.Eligible == nil {
		return "", "", errors.Join(ErrNotStarted, errResponse)
	}
	if !*eligible.Eligible {
		return "", "", ErrRejected
	}
	res, e := s.call(ctx, "payment/v1/token", nil, p)
	if e != nil {
		return "", "", e
	}
	amount, e := res.Amount.Int64()
	if e != nil || amount != p.Amount || strings.TrimSpace(res.PaymentToken) == "" || len(res.PaymentToken) > 4096 || !ValidRedirect(res.PaymentPageURL) {
		return "", "", errResponse
	}
	return res.PaymentToken, res.PaymentPageURL, nil
}

// Inspect the original authenticated token before advancing a transaction. After a
// lost settle response the next inspection can recover the settled purchase.
func (c Client) Outcome(ctx context.Context, cred Credentials, token string, amount int64, inquiryOnly bool) (string, error) {
	s, e := c.login(ctx, cred)
	if e != nil {
		return "", e
	}
	state, e := s.call(ctx, "payment/v1/status", url.Values{"paymentToken": {token}}, nil)
	if e != nil {
		return "", e
	}
	if state.Amount != "" {
		value, e := state.Amount.Int64()
		if e != nil || value != amount {
			return "", errResponse
		}
	}
	body := map[string]string{"paymentToken": token}
	switch step := payments.InstallmentStep(strings.ToUpper(state.Status), true, inquiryOnly); step {
	case "success", "failed":
		return step, nil
	case "wait":
		return "", nil
	case "verify":
		if _, e = s.call(ctx, "payment/v1/verify", nil, body); errors.Is(e, ErrRejected) {
			return "", nil
		} else if e != nil {
			return "", e
		}
	case "settle":
	default:
		return "", errResponse
	}
	if _, e = s.call(ctx, "payment/v1/settle", nil, body); e != nil {
		return "", e
	}
	return "success", nil
}
