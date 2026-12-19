// Package smsir sends purpose-bound codes generated and verified by Inshopa;
// SMS.ir only delivers the configured verification template.
//
// The provider-owned SDK documents the transport contract:
// https://github.com/IPeCompany/SmsPanelV2.DotNet/tree/main/IPE.SmsIrClient
// Its SmsIr, SendRoutes, VerifySendRequest and VerifySendResult sources were
// reviewed on 2026-10-26. These contract checks do not prove live delivery.
package smsir

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	Endpoint         = "https://api.sms.ir/v1/send/verify"
	operationTimeout = 10 * time.Second
	maxResponseBytes = 64 << 10
)

// These errors intentionally omit the recipient, code, key, provider response
// text and underlying transport diagnostics, any of which may contain secrets.
var (
	ErrInvalidConfiguration = errors.New("smsir: invalid configuration")
	ErrInvalidRecipient     = errors.New("smsir: invalid recipient")
	ErrInvalidCode          = errors.New("smsir: invalid verification code")
	ErrRejected             = errors.New("smsir: verification request rejected")
	ErrResponse             = errors.New("smsir: invalid provider response")
	ErrUnavailable          = errors.New("smsir: provider unavailable")
)

// Client is safe for concurrent sends. It has no automatic retry policy:
// a failed or unanswered send can already have consumed provider credit.
// The application must reserve its shared sending budget before calling Send.
type Client struct {
	apiKey     string
	templateID int
	endpoint   string
	timeout    time.Duration
	http       *http.Client
}

type verifyParameter struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

type verifyRequest struct {
	Mobile     string            `json:"Mobile"`
	TemplateID int               `json:"TemplateId"`
	Parameters []verifyParameter `json:"Parameters"`
}

// New creates a client for the fixed SMS.ir HTTPS endpoint. Template credentials
// belong only in private server configuration. It makes no network request.
func New(apiKey string, templateID int) (*Client, error) {
	if apiKey == "" || strings.TrimSpace(apiKey) != apiKey || templateID < 1 {
		return nil, ErrInvalidConfiguration
	}
	for _, b := range []byte(apiKey) {
		if b < 33 || b > 126 {
			return nil, ErrInvalidConfiguration
		}
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	return &Client{
		apiKey: apiKey, templateID: templateID, endpoint: Endpoint, timeout: operationTimeout,
		http: &http.Client{
			Transport: transport,
			// Never forward an API key or verification payload to a redirect.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// CloseIdleConnections releases idle connections; it does not interrupt sends.
func (c *Client) CloseIdleConnections() {
	if c != nil && c.http != nil {
		c.http.CloseIdleConnections()
	}
}

// Send accepts only the application's canonical Iranian phone and six-digit
// ASCII code. The provider's SDK examples use the national ten-digit mobile.
// A successful response means provider acceptance, not handset delivery.
func (c *Client) Send(ctx context.Context, phone, code string) error {
	if len(code) != 6 || !asciiDigits(code) {
		return ErrInvalidCode
	}
	return c.sendTemplate(ctx, phone, []verifyParameter{{Name: "CODE", Value: code}})
}

// SendInvitation uses the separately configured invitation template. A
// template with a fixed inbox link has no dynamic parameters.
func (c *Client) SendInvitation(ctx context.Context, phone, linkParameter, inboxURL string) error {
	parameters := []verifyParameter{}
	if linkParameter != "" {
		parameters = append(parameters, verifyParameter{Name: linkParameter, Value: inboxURL})
	}
	return c.sendTemplate(ctx, phone, parameters)
}

func (c *Client) sendTemplate(ctx context.Context, phone string, parameters []verifyParameter) error {
	if c == nil || c.http == nil || c.apiKey == "" || c.templateID < 1 {
		return ErrInvalidConfiguration
	}
	if len(phone) != 13 || !strings.HasPrefix(phone, "+989") || !asciiDigits(phone[3:]) {
		return ErrInvalidRecipient
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	payload, err := json.Marshal(verifyRequest{
		Mobile: phone[3:], TemplateID: c.templateID,
		Parameters: parameters,
	})
	if err != nil {
		return ErrInvalidCode
	}
	// A non-replayable body also prevents transport-level request replay.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, io.NopCloser(bytes.NewReader(payload)))
	if err != nil {
		return ErrInvalidConfiguration
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-api-key", c.apiKey)
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return ErrRejected
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrResponse
	}
	if len(body) > maxResponseBytes {
		return ErrResponse
	}
	var result struct {
		Status int `json:"status"`
		Data   *struct {
			MessageID int64 `json:"messageId"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &result) != nil {
		return ErrResponse
	}
	if result.Status != 1 {
		return ErrRejected
	}
	if result.Data == nil || result.Data.MessageID < 1 {
		return ErrResponse
	}
	return nil
}

func asciiDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
