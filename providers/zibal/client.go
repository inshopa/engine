// Package zibal implements Zibal's documented normal IPG JSON transport.
//
// Contract reviewed on 2026-10-26:
// https://help.zibal.ir/ipg/
// https://api.zibal.ir/static/helpdocs/ipg.json
// The public help page embeds that OpenAPI document through Scalar. Its normal
// request/verify/inquiry methods are distinct from Lazy payments and from the
// separately authenticated Platform reporting API. No live requests were made
// to verify this adapter. Missing track IDs cannot be recovered by these methods.
package zibal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	Endpoint = "https://gateway.zibal.ir"
	// The normal IPG Request contract requires an integer amount above 1000 IRR.
	MinimumAmountIRR int64 = 1001
	operationTimeout       = 10 * time.Second
	maxResponseBytes       = 64 << 10
)

// Errors never include a merchant code, request body, provider message, callback
// URL or underlying transport diagnostics. An error after Request was sent can
// mean the provider accepted it; it is never permission to repeat initiation.
var (
	ErrConfiguration = errors.New("zibal: invalid configuration")
	ErrInput         = errors.New("zibal: invalid payment input")
	ErrResponse      = errors.New("zibal: invalid provider response")
	ErrUnavailable   = errors.New("zibal: provider unavailable")
)

// State describes only the evidence returned by this operation. A failure does
// not override existing verified local evidence, release stock or authorize a
// new attempt. The application retains its order/reservation/retry policies.
type State string

const (
	StateUnknown  State = "unknown"
	StatePending  State = "pending"
	StateVerified State = "verified"
	StateFailed   State = "failed"
	StateRejected State = "rejected"
)

type Config struct {
	Transport http.RoundTripper
	// Sandbox must be explicit. Sandbox clients accept only merchant "zibal";
	// ordinary clients reject that shared test merchant.
	Sandbox bool
	// Timeout bounds a whole operation, including inquiry after verify 201.
	// Zero uses ten seconds; values above twenty seconds are rejected.
	Timeout time.Duration
}

// Client is safe for concurrent operations. It uses the fixed official HTTPS
// origin, normal certificate validation, no redirects and no initiation retry.
// Each operation receives its immutable gateway version's merchant credential.
type Client struct {
	http     *http.Client
	endpoint string
	timeout  time.Duration
	sandbox  bool
}

func New(cfg Config) (*Client, error) {
	if cfg.Timeout == 0 {
		cfg.Timeout = operationTimeout
	}
	if cfg.Timeout < 0 || cfg.Timeout > 20*time.Second {
		return nil, ErrConfiguration
	}
	transport := cfg.Transport
	if transport == nil {
		transport = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          10,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 5 * time.Second,
			ExpectContinueTimeout: time.Second,
		}
	}
	return &Client{
		endpoint: Endpoint, timeout: cfg.Timeout, sandbox: cfg.Sandbox,
		http: &http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *Client) CloseIdleConnections() {
	if c != nil && c.http != nil {
		c.http.CloseIdleConnections()
	}
}

type RequestInput struct {
	Merchant    string `json:"-"`
	AmountIRR   int64
	CallbackURL string
	// OrderID is required by this adapter for later authenticated correlation,
	// although the provider permits omitting it. It is not an idempotency key.
	OrderID string
}

type RequestResult struct {
	State   State
	Result  int
	TrackID int64
}

// Request performs exactly one initiation request. Persist the local attempt
// before calling and save a returned track ID before disclosing a payment URL.
// Unknown outcomes require investigation, never automatic request replay.
func (c *Client) Request(ctx context.Context, in RequestInput) (RequestResult, error) {
	out := RequestResult{State: StateUnknown}
	if err := c.validMerchant(in.Merchant); err != nil {
		return out, err
	}
	callback, err := url.Parse(in.CallbackURL)
	if err != nil || callback.Hostname() == "" || callback.User != nil || callback.Fragment != "" || (callback.Scheme != "http" && callback.Scheme != "https") || in.AmountIRR < MinimumAmountIRR || !validOrderID(in.OrderID) {
		return out, ErrInput
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var response wireResponse
	err = c.post(ctx, "/v1/request", struct {
		Merchant    string `json:"merchant"`
		Amount      int64  `json:"amount"`
		CallbackURL string `json:"callbackUrl"`
		OrderID     string `json:"orderId"`
	}{in.Merchant, in.AmountIRR, in.CallbackURL, in.OrderID}, &response)
	if err != nil {
		return out, err
	}
	out.Result = *response.Result
	if out.Result == 100 {
		if response.TrackID == nil || *response.TrackID <= 0 {
			return out, ErrResponse
		}
		out.TrackID = *response.TrackID
		out.State = StatePending
	} else if out.Result >= 102 && out.Result <= 116 {
		out.State = StateRejected
	}
	return out, nil
}

// Payment is immutable expected evidence from the local attempt, not callback
// parameters. Merchant is the original credential, TrackID its saved provider
// reference, and OrderID the exact correlation sent during Request.
type Payment struct {
	Merchant  string `json:"-"`
	TrackID   int64
	AmountIRR int64
	OrderID   string
}

// Evidence intentionally omits provider messages and card/customer details.
// Only StateVerified establishes a matching, provider-confirmed paid result.
// Result is the final response code; VerifyResult preserves 201 when Verify
// obtained its proof through Inquiry. TrackID is bound to that authenticated
// request rather than taken from a browser callback.
type Evidence struct {
	State        State
	Result       int
	VerifyResult int
	Status       int
	StatusKnown  bool
	TrackID      int64
	AmountIRR    int64
	OrderID      string
	RefNumber    string
	PaidAt       string
	VerifiedAt   string
	Source       string
}

// Verify confirms a saved payment using its original merchant and reference.
// Result 201 means already verified, but is not itself payment evidence: this
// method obtains Inquiry evidence and compares status, amount and order ID.
func (c *Client) Verify(ctx context.Context, expected Payment) (Evidence, error) {
	if err := c.validPayment(expected); err != nil {
		return Evidence{State: StateUnknown}, err
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	response, err := c.paymentCall(ctx, "/v1/verify", expected)
	if err != nil {
		return Evidence{State: StateUnknown}, err
	}
	verifyResult := *response.Result
	source := "verify"
	if verifyResult == 201 {
		response, err = c.paymentCall(ctx, "/v1/inquiry", expected)
		if err != nil {
			return Evidence{State: StateUnknown, VerifyResult: 201, TrackID: expected.TrackID}, err
		}
		source = "inquiry"
	}
	out := evidence(response, expected, source)
	out.VerifyResult = verifyResult
	if verifyResult == 201 && out.State != StateVerified {
		// Contradictory/missing inquiry proof cannot turn an already-verified
		// response into a failed payment eligible for another attempt.
		out.State = StateUnknown
	}
	return out, nil
}

// Inquiry reports a saved session without verifying an unverified charge.
// A paid-but-unverified status remains pending and still needs Verify. There is
// no normal-IPG lookup by order ID, and zero/missing track IDs are rejected.
func (c *Client) Inquiry(ctx context.Context, expected Payment) (Evidence, error) {
	if err := c.validPayment(expected); err != nil {
		return Evidence{State: StateUnknown}, err
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	response, err := c.paymentCall(ctx, "/v1/inquiry", expected)
	if err != nil {
		return Evidence{State: StateUnknown}, err
	}
	return evidence(response, expected, "inquiry"), nil
}

type wireResponse struct {
	Result     *int        `json:"result"`
	TrackID    *int64      `json:"trackId"`
	Status     *int        `json:"status"`
	Amount     *int64      `json:"amount"`
	OrderID    string      `json:"orderId"`
	RefNumber  json.Number `json:"refNumber"`
	PaidAt     string      `json:"paidAt"`
	VerifiedAt string      `json:"verifiedAt"`
}

func evidence(response wireResponse, expected Payment, source string) Evidence {
	out := Evidence{State: StateUnknown, Result: *response.Result, TrackID: expected.TrackID, OrderID: response.OrderID, RefNumber: response.RefNumber.String(), PaidAt: response.PaidAt, VerifiedAt: response.VerifiedAt, Source: source}
	if response.Status != nil {
		out.Status, out.StatusKnown = *response.Status, true
	}
	if response.Amount != nil {
		out.AmountIRR = *response.Amount
	}
	if response.TrackID != nil && *response.TrackID != expected.TrackID {
		return out
	}
	if response.Amount != nil && *response.Amount != expected.AmountIRR || response.OrderID != "" && response.OrderID != expected.OrderID {
		return out
	}
	if !out.StatusKnown {
		return out
	}
	success := out.Result == 100
	if success && out.Status == 1 {
		if response.Amount != nil && out.AmountIRR == expected.AmountIRR && out.OrderID == expected.OrderID && validReference(out.RefNumber) {
			out.State = StateVerified
		}
		return out
	}
	// 202 includes not-yet-paid sessions; it must never be treated as a
	// blanket terminal failure. Inquiry 100 means the report was generated.
	if source == "inquiry" && success || source == "verify" && out.Result == 202 {
		switch out.Status {
		case -1, 2:
			out.State = StatePending
		case 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 21:
			out.State = StateFailed
		}
	}
	// Internal/unknown and refunded/refunding/reversed states (15/16/18)
	// need separate investigation, not acceptance or a new-payment decision.
	return out
}

func (c *Client) validMerchant(merchant string) error {
	if c == nil || c.http == nil || c.timeout <= 0 {
		return ErrConfiguration
	}
	if !ValidMerchant(merchant, c.sandbox) {
		return ErrInput
	}
	return nil
}

// ValidMerchant applies the same environment binding at admission and at dispatch.
func ValidMerchant(merchant string, sandbox bool) bool {
	if merchant == "" || strings.TrimSpace(merchant) != merchant || sandbox != (merchant == "zibal") {
		return false
	}
	for _, b := range []byte(merchant) {
		if b < 33 || b > 126 {
			return false
		}
	}
	return true
}

func (c *Client) validPayment(expected Payment) error {
	if err := c.validMerchant(expected.Merchant); err != nil {
		return err
	}
	if expected.TrackID <= 0 || expected.AmountIRR <= 0 || !validOrderID(expected.OrderID) {
		return ErrInput
	}
	return nil
}

// MatchesReference requires positive provider evidence before binding a missing
// track ID. Staff recovery only accepts an already verified payment.
func (proof Evidence) MatchesReference(expected Payment, requireVerified bool) bool {
	return proof.Result == 100 && proof.TrackID == expected.TrackID && proof.AmountIRR == expected.AmountIRR && proof.OrderID == expected.OrderID && proof.StatusKnown && (proof.Status == 1 && proof.State == StateVerified || !requireVerified && proof.Status == 2 && proof.State == StatePending)
}

func validOrderID(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\x00\r\n")
}

func validReference(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	positive := false
	for _, b := range []byte(value) {
		if b < '0' || b > '9' {
			return false
		}
		positive = positive || b != '0'
	}
	return positive
}

func (c *Client) paymentCall(ctx context.Context, path string, expected Payment) (wireResponse, error) {
	var response wireResponse
	err := c.post(ctx, path, struct {
		Merchant string `json:"merchant"`
		TrackID  int64  `json:"trackId"`
	}{expected.Merchant, expected.TrackID}, &response)
	return response, err
}

func (c *Client) post(ctx context.Context, path string, body any, out *wireResponse) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return ErrInput
	}
	// A non-replayable body also prevents transport-level POST replay. No
	// Idempotency-Key is sent: normal IPG documents no such contract.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+path, io.NopCloser(bytes.NewReader(payload)))
	if err != nil {
		return ErrConfiguration
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrResponse
	}
	if len(data) > maxResponseBytes || json.Unmarshal(data, out) != nil || out.Result == nil {
		return ErrResponse
	}
	return nil
}

// PaymentURL constructs only the official fixed-origin start URL. The browser
// must preserve a Referer matching the seller's registered website, as required
// by the documented Start method. No caller-selected origin is accepted.
func PaymentURL(trackID int64) (string, error) {
	if trackID <= 0 {
		return "", ErrInput
	}
	return Endpoint + "/start/" + strconv.FormatInt(trackID, 10), nil
}
