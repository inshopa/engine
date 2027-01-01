// Package snapppay implements the Self-CMS installment purchase protocol.
package snapppay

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

var ErrNotStarted = errors.New("SnappPay purchase not issued")
var ErrRejected = errors.New("SnappPay rejected request")
var invalid = errors.New("invalid SnappPay response")

type Credentials struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	Category     string `json:"category"`
}

func (c Credentials) Valid() bool {
	for _, v := range []string{c.ClientID, c.ClientSecret, c.Username, c.Password, c.Category} {
		if strings.TrimSpace(v) == "" || len(v) > 2048 {
			return false
		}
	}
	if len(c.Category) > 800 {
		return false
	}
	return true
}

type Item struct {
	ID         int    `json:"id"`
	Amount     int64  `json:"amount"`
	Count      int64  `json:"count"`
	Name       string `json:"name"`
	Category   string `json:"category"`
	Commission int    `json:"commissionType"`
}
type Cart struct {
	ID               int    `json:"cartId"`
	Items            []Item `json:"cartItems"`
	Total            int64  `json:"totalAmount"`
	Shipping         int64  `json:"shippingAmount"`
	ShippingIncluded bool   `json:"isShipmentIncluded"`
	Tax              int64  `json:"taxAmount"`
	TaxIncluded      bool   `json:"isTaxIncluded"`
}
type Purchase struct {
	Amount        int64    `json:"amount"`
	Mobile        string   `json:"mobile"`
	Discount      int64    `json:"discountAmount"`
	External      int64    `json:"externalSourceAmount"`
	ReturnURL     string   `json:"returnURL"`
	TransactionID string   `json:"transactionId"`
	Methods       []string `json:"forcedPaymentMethodTypes"`
	Carts         []Cart   `json:"cartList"`
}
type Offer struct {
	Eligible    bool   `json:"eligible"`
	Title       string `json:"title_message"`
	Description string `json:"description"`
}
type Client struct{ Transport http.RoundTripper }
type Session struct {
	client       Client
	base, access string
}
type result struct {
	Offer
	PaymentToken, PaymentPageURL, TransactionID, Status string
}

func ValidRedirect(raw string) bool {
	u, e := url.ParseRequestURI(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || strings.ContainsAny(raw, "\\\r\n\t ") {
		return false
	}
	host := strings.ToLower(u.Host)
	return host == "snapppay.ir" || strings.HasSuffix(host, ".snapppay.ir")
}

const ProductionURL = "https://api.snapppay.ir"

// Base selects the configured environment. A stage must not resolve to the
// default or configured production origin, including alternate URL spellings.
func Base(live, stage string, test bool) string {
	if live == "" && test {
		live = ProductionURL
	}
	prod := ServiceURL(live)
	if !test || prod == "" {
		return prod
	}
	target := ServiceURL(stage)
	if target == "" || target == prod || target == ServiceURL(ProductionURL) {
		return ""
	}
	return target
}

// Base URLs are operator-configured from the merchant portal, separately for each environment.
func ServiceURL(raw string) string {
	u, e := url.ParseRequestURI(strings.TrimSpace(raw))
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.ContainsAny(raw, "#\\") || u.User != nil {
		return ""
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 || strconv.Itoa(int(port)) != u.Port() {
			return ""
		}
		if port == 443 {
			u.Host = strings.TrimSuffix(u.Host, ":443")
		}
	}
	u.Host = strings.ToLower(strings.TrimSuffix(u.Host, "."))
	if u.Host == "" || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	switch strings.TrimRight(u.Path, "/") {
	case "":
		return strings.TrimRight(u.String(), "/") + "/api/online/"
	case "/api/online":
		return strings.TrimRight(u.String(), "/") + "/"
	default:
		return ""
	}
}
func (c Client) send(r *http.Request, out any) error {
	h := http.Client{Transport: c.Transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := h.Do(r)
	if e != nil {
		return errors.New("SnappPay unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("SnappPay HTTP request unsuccessful")
	}
	const limit = 128 << 10
	b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil || len(b) > limit || json.Unmarshal(b, out) != nil {
		return invalid
	}
	return nil
}
func (c Client) Login(ctx context.Context, base string, cred Credentials) (Session, error) {
	if base == "" || !cred.Valid() {
		return Session{}, errors.New("SnappPay access unavailable")
	}
	f := url.Values{"grant_type": {"password"}, "scope": {"online-merchant"}, "username": {cred.Username}, "password": {cred.Password}}
	r, e := http.NewRequestWithContext(ctx, "POST", base+"v1/oauth/token", strings.NewReader(f.Encode()))
	if e != nil {
		return Session{}, e
	}
	r.SetBasicAuth(cred.ClientID, cred.ClientSecret)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var reply struct {
		Access string `json:"access_token"`
	}
	if e = c.send(r, &reply); e != nil {
		return Session{}, e
	}
	if reply.Access == "" {
		return Session{}, invalid
	}
	return Session{c, base, reply.Access}, nil
}
func (s Session) call(ctx context.Context, path string, q url.Values, in any) (result, error) {
	method := "GET"
	var body io.Reader
	if in != nil {
		b, e := json.Marshal(in)
		if e != nil {
			return result{}, e
		}
		body = bytes.NewReader(b)
		method = "POST"
	}
	target := s.base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	r, e := http.NewRequestWithContext(ctx, method, target, body)
	if e != nil {
		return result{}, e
	}
	r.Header.Set("Authorization", "Bearer "+s.access)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	var reply struct {
		Successful *bool
		Response   result
	}
	if e = s.client.send(r, &reply); e != nil {
		return result{}, e
	}
	if reply.Successful == nil {
		return result{}, invalid
	}
	if !*reply.Successful {
		return result{}, ErrRejected
	}
	return reply.Response, nil
}
func (s Session) Eligible(ctx context.Context, amount int64) (Offer, error) {
	r, e := s.call(ctx, "offer/v1/eligible", url.Values{"amount": {strconv.FormatInt(amount, 10)}, "paymentMethodTypes": {"INSTALLMENT"}}, nil)
	if e == nil && r.Eligible && (strings.TrimSpace(r.Title) == "" || strings.TrimSpace(r.Description) == "") {
		return Offer{}, invalid
	}
	return r.Offer, e
}
func (s Session) Start(ctx context.Context, p Purchase) (string, string, error) {
	offer, e := s.Eligible(ctx, p.Amount)
	if e != nil || !offer.Eligible {
		return "", "", ErrNotStarted
	}
	r, e := s.call(ctx, "payment/v1/token", nil, p)
	if e != nil {
		return "", "", e
	}
	if strings.TrimSpace(r.PaymentToken) == "" || len(r.PaymentToken) > 4096 || !ValidRedirect(r.PaymentPageURL) {
		return "", "", invalid
	}
	return r.PaymentToken, r.PaymentPageURL, nil
}

// A successful status, verify or settle response must identify this exact purchase.
func (s Session) Outcome(ctx context.Context, token, transaction string, allowVerify, inquiryOnly bool) (string, error) {
	r, e := s.call(ctx, "payment/v1/status", url.Values{"paymentToken": {token}}, nil)
	if e != nil {
		return "", e
	}
	if r.TransactionID != transaction {
		return "", invalid
	}
	body := map[string]string{"paymentToken": token}
	if r.Status == "CANCEL" {
		return "failed", nil
	}
	switch step := payments.InstallmentStep(r.Status, allowVerify, inquiryOnly); step {
	case "success", "failed":
		return step, nil
	case "wait":
		return "", nil
	case "verify":
		r, e = s.call(ctx, "payment/v1/verify", nil, body)
		if e != nil {
			return "", e
		}
		if r.TransactionID != transaction {
			return "", invalid
		}
	case "settle":
	default:
		return "", invalid
	}
	r, e = s.call(ctx, "payment/v1/settle", nil, body)
	if e != nil {
		return "", e
	}
	if r.TransactionID != transaction {
		return "", invalid
	}
	return "success", nil
}

func TransactionID(attempt string) string { return "S" + strings.ReplaceAll(attempt, "-", "") }

func ValidReturn(form url.Values, attempt string, amount int64) bool {
	return len(form["transactionId"]) == 1 && form.Get("transactionId") == TransactionID(attempt) &&
		len(form["amount"]) == 1 && form.Get("amount") == strconv.FormatInt(amount, 10) &&
		len(form["state"]) == 1 && (form.Get("state") == "OK" || form.Get("state") == "FAILED")
}
