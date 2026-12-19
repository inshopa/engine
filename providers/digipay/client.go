package digipay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const api = "https://api.mydigipay.com/digipay/api/"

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
	return !strings.Contains(c.ClientID, ":")
}

type Item struct {
	ProductCode string `json:"productCode"`
	Brand       string `json:"brand,omitempty"`
	ProductType int16  `json:"productType,omitempty"`
	Count       int64  `json:"count"`
}
type basket struct {
	ID    string `json:"basketId"`
	Items []Item `json:"items"`
}
type apiResult struct {
	Status *int `json:"status"`
}

func (r apiResult) success() bool { return r.Status != nil && *r.Status == 0 }

type Ticket struct {
	Result      apiResult `json:"result"`
	Ticket      string    `json:"ticket"`
	RedirectURL string    `json:"redirectUrl"`
}
type proof struct {
	Result         apiResult `json:"result"`
	TrackingCode   string
	ProviderID     string
	Amount         int64
	PaymentGateway int
}
type Client struct{ Transport http.RoundTripper }

var errResponse = errors.New("invalid DigiPay response")
var ErrLogin = errors.New("DigiPay authentication unsuccessful")
var ErrRejected = errors.New("DigiPay rejected the request")
var tracking = regexp.MustCompile(`^[0-9]{1,100}$`)

func ValidTracking(v string) bool { return tracking.MatchString(v) }
func ValidRedirect(v string) bool {
	u, e := url.Parse(v)
	return e == nil && u.Scheme == "https" && u.Host == "www.mydigipay.com" && u.User == nil && u.Path != "/" && u.Path != ""
}
func (c Client) post(ctx context.Context, path, auth, content string, body io.Reader, out any) error {
	req, e := http.NewRequestWithContext(ctx, "POST", api+path, body)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", content)
	req.Header.Set("Agent", "WEB")
	req.Header.Set("Digipay-Version", "2026-12-06")
	h := http.Client{Transport: c.Transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := h.Do(req)
	if e != nil {
		return errors.New("DigiPay service unreachable")
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != 408 && res.StatusCode != 429 {
		return ErrRejected
	}
	if res.StatusCode != http.StatusOK {
		return errResponse
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if e != nil || json.Unmarshal(data, out) != nil {
		return errResponse
	}
	return nil
}
func (c Client) call(ctx context.Context, cred Credentials, path string, in, out any) error {
	if !cred.Valid() {
		return errors.New("invalid DigiPay credentials")
	}
	params := url.Values{"grant_type": {"password"}, "username": {cred.Username}, "password": {cred.Password}}
	var login struct {
		Token string `json:"access_token"`
	}
	e := c.post(ctx, "oauth/token", "Basic "+base64.StdEncoding.EncodeToString([]byte(cred.ClientID+":"+cred.ClientSecret)), "application/x-www-form-urlencoded", strings.NewReader(params.Encode()), &login)
	if e != nil {
		return ErrLogin
	}
	if login.Token == "" {
		return ErrLogin
	}
	body, e := json.Marshal(in)
	if e != nil {
		return e
	}
	return c.post(ctx, path, "Bearer "+login.Token, "application/json; charset=UTF-8", bytes.NewReader(body), out)
}
func (c Client) Request(ctx context.Context, cred Credentials, attempt string, amount int64, phone, callback string, items []Item) (Ticket, error) {
	var out Ticket
	// A digest of the attempt UUID fits DigiPay's 30-character basket ID limit.
	sum := sha256.Sum256([]byte(attempt))
	b := basket{base64.RawURLEncoding.EncodeToString(sum[:18]), items}
	in := map[string]any{"providerId": attempt, "amount": amount, "cellNumber": phone, "callbackUrl": callback, "basketDetailsDto": b}
	e := c.call(ctx, cred, "tickets/business?type=11", in, &out)
	if e == nil && (!out.Result.success() || strings.TrimSpace(out.Ticket) == "" || !ValidRedirect(out.RedirectURL)) {
		e = errResponse
	}
	return out, e
}
func (c Client) Verify(ctx context.Context, cred Credentials, attempt, code string, amount int64) error {
	var out proof
	if !ValidTracking(code) {
		return ErrRejected
	}
	e := c.call(ctx, cred, "purchases/verify?type=13", map[string]string{"trackingCode": code, "providerId": attempt}, &out)
	if e != nil {
		return e
	}
	if !out.Result.success() || out.TrackingCode != code || out.ProviderID != attempt || out.Amount != amount || out.PaymentGateway != 10 {
		return errResponse
	}
	return nil
}
func (c Client) Deliver(ctx context.Context, cred Credentials, invoice, code string, date int64, products []string) error {
	var out struct {
		Result apiResult `json:"result"`
	}
	e := c.call(ctx, cred, "purchases/deliver?type=13", map[string]any{"deliveryDate": date, "invoiceNumber": invoice, "trackingCode": code, "products": products}, &out)
	if e == nil && (!out.Result.success()) {
		return errResponse
	}
	return e
}
