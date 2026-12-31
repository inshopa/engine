package bankipg

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

const IranKishMaxAmountIRR = 999999999999
const iranKishAPI = "https://ikc.shaparak.ir/api/v3"
const IranKishStartURL = "https://ikc.shaparak.ir/iuiv3/IPG/Index/"

var iranKishToken = regexp.MustCompile("^[a-zA-Z0-9_-]{1,256}$")

func ValidIranKishToken(s string) bool { return iranKishToken.MatchString(s) }

type IranKishCredential struct {
	TerminalID string `json:"terminalId"`
	AcceptorID string `json:"acceptorId"`
	PassPhrase string `json:"passPhrase"`
	PublicKey  string `json:"publicKey"`
}

func (c IranKishCredential) envelope(amount int64) (map[string]string, error) {
	invalid := errors.New("invalid Iran Kish purchase instruction")
	if amount <= 0 || amount > IranKishMaxAmountIRR || c.TerminalID == "" || c.AcceptorID == "" || c.PassPhrase == "" {
		return nil, invalid
	}
	plain, err := hex.DecodeString(fmt.Sprintf("%s%s%012d00", c.TerminalID, c.PassPhrase, amount))
	if err != nil {
		return nil, invalid
	}
	block, _ := pem.Decode([]byte(c.PublicKey))
	if block == nil {
		return nil, invalid
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, invalid
	}
	pub, ok := key.(*rsa.PublicKey)
	if !ok {
		return nil, invalid
	}
	secret := make([]byte, 16)
	iv := make([]byte, aes.BlockSize)
	if _, err = rand.Read(secret); err != nil {
		return nil, err
	}
	if _, err = rand.Read(iv); err != nil {
		return nil, err
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	for i := 0; i < pad; i++ {
		plain = append(plain, byte(pad))
	}
	aesBlock, err := aes.NewCipher(secret)
	if err != nil {
		return nil, err
	}
	cipher.NewCBCEncrypter(aesBlock, iv).CryptBlocks(plain, plain)
	digest := sha256.Sum256(plain)
	sealed, err := rsa.EncryptPKCS1v15(rand.Reader, pub, append(secret, digest[:]...))
	if err != nil {
		return nil, invalid
	}
	return map[string]string{"iv": hex.EncodeToString(iv), "data": hex.EncodeToString(sealed)}, nil
}

// Validate the supplied terminal material before making it selectable at checkout.
func (c IranKishCredential) Valid() bool {
	if !digitsOnly.MatchString(c.TerminalID) || len(c.TerminalID) > 32 ||
		!digitsOnly.MatchString(c.AcceptorID) || len(c.AcceptorID) > 32 ||
		len(c.PassPhrase) > 512 || len(c.PublicKey) > 8192 {
		return false
	}
	_, err := c.envelope(1)
	return err == nil
}

var digitsOnly = regexp.MustCompile(`^[0-9]+$`)

func (c Client) iranKishCall(ctx context.Context, path string, payload any, result any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	data, err := c.post(ctx, iranKishAPI+path, "application/json", "", body)
	if err != nil {
		return err
	}
	var reply struct {
		Status       bool            `json:"status"`
		ResponseCode string          `json:"responseCode"`
		Result       json.RawMessage `json:"result"`
	}
	if json.Unmarshal(data, &reply) != nil || !reply.Status || reply.ResponseCode != "00" || len(reply.Result) == 0 || string(reply.Result) == "null" {
		return errResponse
	}
	if json.Unmarshal(reply.Result, result) != nil {
		return errResponse
	}
	return nil
}

func (c Client) IranKishRequest(ctx context.Context, cred IranKishCredential, p Payment) (string, error) {
	envelope, err := cred.envelope(p.Amount)
	if err != nil {
		return "", ErrNotStarted
	}
	request := map[string]any{
		"terminalId": cred.TerminalID, "acceptorId": cred.AcceptorID, "transactionType": "Purchase",
		"amount": p.Amount, "requestId": strconv.FormatInt(p.OrderID, 10),
		"requestTimestamp": time.Now().Unix(), "revertUri": p.Callback,
	}

	var result struct{ Token string }
	err = c.iranKishCall(ctx, "/tokenization/make", map[string]any{"request": request, "authenticationEnvelope": envelope}, &result)
	if err != nil {
		return "", err
	}
	if !ValidIranKishToken(result.Token) {
		return "", errResponse
	}
	return result.Token, nil
}

func (c Client) IranKishOutcome(ctx context.Context, cred IranKishCredential, p Payment, token string) (string, error) {
	if !ValidIranKishToken(token) {
		return "", errResponse
	}
	var inquiry struct {
		TerminalID, AcceptorID                           string
		RequestID, TokenIdentity                         string
		RetrievalReferenceNumber, SystemTraceAuditNumber string
		ResponseCode, TransactionType                    string
		Amount                                           int64
		IsVerified, IsReversed                           *bool
	}

	err := c.iranKishCall(ctx, "/inquiry/single", map[string]any{"terminalId": cred.TerminalID, "passPhrase": cred.PassPhrase, "findOption": 2, "tokenIdentity": token}, &inquiry)
	if err != nil {
		return "", err
	}
	if inquiry.TokenIdentity != token || inquiry.RequestID != strconv.FormatInt(p.OrderID, 10) ||
		inquiry.TerminalID != cred.TerminalID || inquiry.AcceptorID != cred.AcceptorID ||
		inquiry.Amount != p.Amount || inquiry.TransactionType != "Purchase" ||
		inquiry.IsReversed == nil || inquiry.IsVerified == nil {
		return "", errResponse
	}
	if *inquiry.IsReversed {
		return "failed", nil
	}
	if inquiry.ResponseCode != "00" || inquiry.RetrievalReferenceNumber == "" || inquiry.SystemTraceAuditNumber == "" {
		return "", nil
	}
	if *inquiry.IsVerified {
		return "success", nil
	}
	var confirmation struct {
		ResponseCode, RetrievalReferenceNumber, SystemTraceAuditNumber string
		Amount                                                         json.Number
	}
	err = c.iranKishCall(ctx, "/confirmation/purchase", map[string]string{"terminalId": cred.TerminalID, "tokenIdentity": token, "retrievalReferenceNumber": inquiry.RetrievalReferenceNumber, "systemTraceAuditNumber": inquiry.SystemTraceAuditNumber}, &confirmation)
	if err != nil {
		return "", err
	}
	amount, err := confirmation.Amount.Int64()
	if err != nil || amount != p.Amount || confirmation.ResponseCode != "00" ||
		confirmation.RetrievalReferenceNumber != inquiry.RetrievalReferenceNumber ||
		confirmation.SystemTraceAuditNumber != inquiry.SystemTraceAuditNumber {
		return "", errResponse
	}
	return "success", nil
}
