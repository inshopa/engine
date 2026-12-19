package payping

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

const baseURL = "https://api.payping.ir/v3"

var codePattern = regexp.MustCompile("(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
var tokenPattern = regexp.MustCompile("^[A-Za-z0-9._~+/-]+=*$")

func ValidCode(code string) bool       { return codePattern.MatchString(code) }
func ValidToken(token string) bool     { return len(token) <= 8192 && tokenPattern.MatchString(token) }
func ValidAmountIRR(amount int64) bool { return amount >= 10000 && amount%10 == 0 }
func StartURL(code string) string      { return baseURL + "/pay/start/" + code }

type Client struct{ Transport http.RoundTripper }

type Payment struct {
	Code         string `json:"code"`
	ClientRefID  string `json:"clientRefId"`
	Amount       int64  `json:"amount"`
	PaymentRefID int64  `json:"paymentRefId"`
}
type Report struct {
	Payment
	Status *int   `json:"paymentStatus"`
	RefID  string `json:"refId"`
}

func (c Client) call(ctx context.Context, method, path, token string, input, result any) (int, error) {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Transport: c.Transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return 0, errors.New("PayPing is unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, fmt.Errorf("PayPing returned HTTP %d", res.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(result)
	if err != nil {
		return res.StatusCode, errors.New("invalid PayPing response")
	}
	return res.StatusCode, nil
}

func (c Client) Request(ctx context.Context, token string, amountIRR int64, callback, attempt, phone, name string) (string, int, error) {
	if !ValidAmountIRR(amountIRR) {
		return "", 0, errors.New("invalid PayPing amount")
	}
	input := map[string]any{"amount": amountIRR / 10, "returnUrl": callback, "clientRefId": attempt, "payerIdentity": phone, "payerName": name, "description": "پرداخت سفارش فروشگاه"}
	var result struct {
		PaymentCode string `json:"paymentCode"`
		Amount      int64  `json:"amount"`
	}
	status, err := c.call(ctx, http.MethodPost, "/pay", token, input, &result)
	if err != nil {
		return "", status, err
	}
	if !ValidCode(result.PaymentCode) || result.Amount != amountIRR/10 {
		return "", status, errors.New("invalid PayPing payment instruction")
	}
	return result.PaymentCode, status, nil
}

func (c Client) Report(ctx context.Context, token, code string) (Report, error) {
	var result Report
	if !ValidCode(code) {
		return result, errors.New("invalid PayPing payment code")
	}
	_, err := c.call(ctx, http.MethodGet, "/report/"+code, token, nil, &result)
	return result, err
}

func (c Client) Verify(ctx context.Context, token, code string, refID, amountIRR int64) (Payment, error) {
	var result Payment
	_, err := c.call(ctx, http.MethodPost, "/pay/verify", token, map[string]any{"paymentCode": code, "paymentRefId": refID, "amount": amountIRR / 10}, &result)
	return result, err
}
