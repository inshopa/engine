// Package zarinpal implements the normal ZarinPal v4 payment gateway.
// https://www.zarinpal.com/docs/paymentGateway/connectToGateway.html
package zarinpal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	liveOrigin             = "https://payment.zarinpal.com"
	sandboxOrigin          = "https://sandbox.zarinpal.com"
	MinimumAmountIRR int64 = 1000
)

var (
	merchantPattern  = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
	authorityPattern = regexp.MustCompile("^[AS][a-zA-Z0-9]{35}$")
	ErrInput         = errors.New("zarinpal: invalid input")
	ErrUnavailable   = errors.New("zarinpal: provider unavailable")
	ErrResponse      = errors.New("zarinpal: unrecognized response")
)

type Client struct {
	origin  string
	sandbox bool
	http    *http.Client
}

func New(sandbox bool) *Client {
	return NewWithTransport(sandbox, nil)
}
func NewWithTransport(sandbox bool, transport http.RoundTripper) *Client {
	origin := liveOrigin
	if sandbox {
		origin = sandboxOrigin
	}
	return &Client{origin: origin, sandbox: sandbox, http: &http.Client{
		Transport:     transport,
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func ValidMerchant(merchant string) bool { return merchantPattern.MatchString(merchant) }

func (c *Client) ValidAuthority(authority string) bool {
	return authorityPattern.MatchString(authority) && (authority[0] == 'S') == c.sandbox
}

func (c *Client) RedirectURL(authority string) (string, error) {
	if !c.ValidAuthority(authority) {
		return "", ErrInput
	}
	return c.origin + "/pg/StartPay/" + authority, nil
}

type Result struct {
	Code        int
	Authority   string
	ReferenceID int64
	Status      string
}

// Request uses the local attempt ID as the merchant's order reference.
func (c *Client) Request(ctx context.Context, merchant string, amount int64, callback, attemptID string) (Result, error) {
	u, err := url.Parse(callback)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || amount < MinimumAmountIRR || strings.TrimSpace(attemptID) == "" {
		return Result{}, ErrInput
	}
	result, err := c.post(ctx, "request", merchant, map[string]any{
		"amount": amount, "currency": "IRR", "callback_url": callback,
		"description": "پرداخت سفارش فروشگاه", "metadata": map[string]string{"order_id": attemptID},
	})
	if err == nil && result.Code == 100 && !c.ValidAuthority(result.Authority) {
		return Result{}, ErrResponse
	}
	return result, err
}

// Verify submits the original amount against a previously bound authority.
func (c *Client) Verify(ctx context.Context, merchant, authority string, amount int64) (Result, error) {
	if !c.ValidAuthority(authority) || amount < MinimumAmountIRR {
		return Result{}, ErrInput
	}
	return c.post(ctx, "verify", merchant, map[string]any{"authority": authority, "amount": amount})
}

// Inquiry returns the remote status. Only Verify confirms the order amount.
func (c *Client) Inquiry(ctx context.Context, merchant, authority string) (Result, error) {
	if !c.ValidAuthority(authority) {
		return Result{}, ErrInput
	}
	return c.post(ctx, "inquiry", merchant, map[string]any{"authority": authority})
}

func (c *Client) post(ctx context.Context, operation, merchant string, fields map[string]any) (Result, error) {
	if !ValidMerchant(merchant) {
		return Result{}, ErrInput
	}
	fields["merchant_id"] = merchant
	body, err := json.Marshal(fields)
	if err != nil {
		return Result{}, ErrInput
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+"/pg/v4/payment/"+operation+".json", bytes.NewReader(body))
	if err != nil {
		return Result{}, ErrInput
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return Result{}, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 500 || (res.StatusCode >= 300 && res.StatusCode < 400) {
		return Result{}, ErrUnavailable
	}
	const limit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit {
		return Result{}, ErrResponse
	}
	var envelope struct {
		Data   json.RawMessage
		Errors json.RawMessage
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return Result{}, ErrResponse
	}
	var failure struct{ Code int }
	if json.Unmarshal(envelope.Errors, &failure) == nil && failure.Code < 0 {
		return Result{Code: failure.Code}, nil
	}
	var data struct {
		Code        int
		Authority   string
		ReferenceID int64 `json:"ref_id"`
		Status      string
	}
	if res.StatusCode >= 300 || json.Unmarshal(envelope.Data, &data) != nil || data.Code == 0 {
		return Result{}, ErrResponse
	}
	return Result{Code: data.Code, Authority: data.Authority, ReferenceID: data.ReferenceID, Status: data.Status}, nil
}
