package bankipg

import (
	"bytes"
	"context"
	"crypto/des"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type SadadCredential struct {
	MerchantID string
	TerminalID string
	Key        string
}

func (s SadadCredential) Valid() bool {
	key, err := base64.StdEncoding.DecodeString(s.Key)
	return decimalID(s.MerchantID) && decimalID(s.TerminalID) && err == nil && len(key) == 24
}
func decimalID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Sadad mandates TripleDES ECB with PKCS7 padding for SignData only.
func (s SadadCredential) sign(value string) (string, error) {
	key, err := base64.StdEncoding.DecodeString(s.Key)
	if err != nil {
		return "", errors.New("invalid Sadad key")
	}
	block, err := des.NewTripleDESCipher(key)
	if err != nil {
		return "", err
	}
	size := block.BlockSize()
	pad := size - len(value)%size
	b := append([]byte(value), bytes.Repeat([]byte{byte(pad)}, pad)...)
	for i := 0; i < len(b); i += size {
		block.Encrypt(b[i:i+size], b[i:i+size])
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

type sadadReply struct {
	ResCode, Amount, OrderID json.Number
	Token, RetrivalRefNo     string
}

func (c Client) sadad(ctx context.Context, path string, input any) (sadadReply, error) {
	var out sadadReply
	body, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	raw, err := c.post(ctx, "https://sadad.shaparak.ir/api/v0/"+path, "application/json", "", body)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out) != nil || out.ResCode == "" {
		return out, errResponse
	}
	return out, nil
}
func (c Client) SadadRequest(ctx context.Context, s SadadCredential, p Payment) (string, error) {
	sign, err := s.sign(fmt.Sprintf("%s;%d;%d", s.TerminalID, p.OrderID, p.Amount))
	if err != nil {
		return "", ErrNotStarted
	}
	out, err := c.sadad(ctx, "Request/PaymentRequest", map[string]any{"MerchantId": s.MerchantID, "TerminalId": s.TerminalID, "OrderId": p.OrderID, "Amount": p.Amount, "LocalDateTime": time.Now().Format(time.RFC3339), "ReturnUrl": p.Callback, "SignData": sign})
	if err != nil {
		return "", err
	}
	switch out.ResCode.String() {
	case "0":
		if RedirectURL("sadad", out.Token) != "" {
			return out.Token, nil
		}
	case "3", "23", "58", "61", "1000", "1101":
		return "", ErrRejected
	}
	return "", errResponse
}
func (c Client) SadadVerify(ctx context.Context, s SadadCredential, token string, p Payment) (bool, error) {
	if RedirectURL("sadad", token) == "" {
		return false, errResponse
	}
	sign, err := s.sign(token)
	if err != nil {
		return false, err
	}
	out, err := c.sadad(ctx, "Advice/Verify", map[string]string{"Token": token, "SignData": sign})
	if err != nil {
		return false, err
	}
	// An expired verification window alone cannot establish the final financial outcome.
	if out.ResCode != "0" && out.ResCode != "100" {
		return false, nil
	}
	matchesOrder := out.OrderID.String() == strconv.FormatInt(p.OrderID, 10) && out.Amount.String() == strconv.FormatInt(p.Amount, 10)
	hasReference := decimalID(out.RetrivalRefNo) && strings.Trim(out.RetrivalRefNo, "0") != ""
	return matchesOrder && hasReference, nil
}
