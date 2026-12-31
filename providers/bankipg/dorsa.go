package bankipg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const dorsaHost = "https://pep.shaparak.ir/"

var dorsaURLID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,256}$")

type DorsaCredential struct {
	Username, Password, Cluster string
	Terminal                    int64
}

func (c DorsaCredential) base() string {
	switch c.Cluster {
	case "dorsa1", "dorsa2", "dorsa3", "nvcservice":
		return dorsaHost + c.Cluster
	}
	return ""
}
func (c DorsaCredential) Valid() bool {
	return c.base() != "" && c.Username != "" && c.Password != "" && len(c.Password) <= 512 && c.Terminal > 0
}
func (c DorsaCredential) RedirectURL(id string) string {
	if c.base() == "" || !dorsaURLID.MatchString(id) {
		return ""
	}
	return c.base() + "/" + id
}

type dorsaSession struct {
	client        Client
	merchant      DorsaCredential
	origin, token string
}

func (s dorsaSession) post(ctx context.Context, path string, input, output any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.merchant.base()+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", s.origin)
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	raw, err := s.client.send(req)
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, output) != nil {
		return errResponse
	}
	return nil
}
func (c Client) dorsaLogin(ctx context.Context, merchant DorsaCredential, callback string) (dorsaSession, error) {
	s := dorsaSession{client: c, merchant: merchant}
	origin, err := url.Parse(callback)
	if err != nil || origin.Scheme != "https" || origin.Host == "" || origin.User != nil || !merchant.Valid() {
		return s, errors.New("invalid Dorsa configuration")
	}
	s.origin = origin.Scheme + "://" + origin.Host + "/"
	var auth struct {
		ResultCode *int
		Token      string
	}
	err = s.post(ctx, "/token/getToken", map[string]string{"username": merchant.Username, "password": merchant.Password}, &auth)
	if err != nil {
		return s, err
	}
	if auth.ResultCode == nil || *auth.ResultCode != 0 || auth.Token == "" || strings.ContainsAny(auth.Token, " \t\r\n") {
		return s, errResponse
	}
	s.token = auth.Token
	return s, nil
}

var ErrNotStarted = errors.New("bank purchase not sent")

func (c Client) DorsaRequest(ctx context.Context, merchant DorsaCredential, p Payment, phone string) (string, error) {
	s, err := c.dorsaLogin(ctx, merchant, p.Callback)
	// The purchase endpoint has not been called when authentication fails.
	if err != nil {
		return "", ErrNotStarted
	}
	input := map[string]any{
		"amount": p.Amount, "invoice": strconv.FormatInt(p.OrderID, 10),
		"invoiceDate": time.Now().Format("2006-01-02"),
		"serviceCode": "8", "serviceType": "PURCHASE",
		"terminalNumber": merchant.Terminal, "callbackApi": p.Callback, "mobileNumber": phone,
	}
	var reply struct {
		ResultCode *int
		Data       struct{ URL, URLID string }
	}
	if err = s.post(ctx, "/api/payment/purchase", input, &reply); err != nil {
		return "", err
	}
	if reply.ResultCode == nil {
		return "", errResponse
	}
	switch *reply.ResultCode {
	case 0:
		target := merchant.RedirectURL(reply.Data.URLID)
		if target != "" && reply.Data.URL == target {
			return reply.Data.URLID, nil
		}
	case 13000, 13010, 13351, 13402, 13422, 13427:
		return "", ErrRejected
	}
	return "", errResponse
}

type dorsaEvidence struct {
	Invoice, URL, ReferenceNumber string
	Amount                        int64
	Status                        *int
}
type dorsaPaymentReply struct {
	ResultCode *int
	Data       dorsaEvidence
}

func (c Client) DorsaOutcome(ctx context.Context, merchant DorsaCredential, p Payment, token string) (string, error) {
	if merchant.RedirectURL(token) == "" {
		return "", errResponse
	}
	s, err := c.dorsaLogin(ctx, merchant, p.Callback)
	if err != nil {
		return "", err
	}
	invoice := strconv.FormatInt(p.OrderID, 10)
	var inquiry dorsaPaymentReply
	err = s.post(ctx, "/api/payment/payment-inquiry", map[string]any{"invoiceId": invoice, "checkVerify": true}, &inquiry)
	if err != nil {
		return "", err
	}
	proof := inquiry.Data
	if inquiry.ResultCode == nil || *inquiry.ResultCode != 0 || proof.Status == nil || proof.Invoice != invoice || proof.Amount != p.Amount || proof.URL != token {
		return "", nil
	}
	switch *proof.Status {
	case 13025, 13033:
		return "failed", nil
	case 13029:
		if proof.ReferenceNumber != "" {
			return "success", nil
		}
	case 0:
		var confirm dorsaPaymentReply
		err = s.post(ctx, "/api/payment/confirm-transactions", map[string]string{"invoice": invoice, "urlId": token}, &confirm)
		if err != nil {
			return "", err
		}
		if confirm.ResultCode != nil && *confirm.ResultCode == 0 && confirm.Data.Invoice == invoice && confirm.Data.Amount == p.Amount && confirm.Data.ReferenceNumber != "" && (proof.ReferenceNumber == "" || confirm.Data.ReferenceNumber == proof.ReferenceNumber) {
			return "success", nil
		}
	}
	return "", nil
}
