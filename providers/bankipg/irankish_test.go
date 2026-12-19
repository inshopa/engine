package bankipg

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestIranKishConfirmationEvidence(t *testing.T) {
	cred := IranKishCredential{TerminalID: "12345678", AcceptorID: "1234", PassPhrase: "test"}
	p := Payment{OrderID: 71, Amount: 110000}
	for _, tc := range []struct {
		name, wrapper, amount, receipt string
		reversed                       bool
		want                           string
	}{
		{"confirmed", "00", "110000", "98123", false, "success"},
		{"wrong amount", "00", "10000", "98123", false, ""},
		{"wrong receipt", "00", "110000", "other", false, ""},
		{"unsuccessful envelope", "99", "110000", "98123", false, ""},
		{"reversed", "00", "110000", "98123", true, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Client{Transport: dorsaTransport(func(r *http.Request) (*http.Response, error) {
				code := "00"
				var result map[string]any
				switch r.URL.Path {
				case "/api/v3/inquiry/single":
					result = map[string]any{"terminalId": "12345678", "acceptorId": "1234", "requestId": "71", "tokenIdentity": "ik123", "responseCode": "00", "amount": 110000, "transactionType": "Purchase", "isVerified": false, "isReversed": tc.reversed, "retrievalReferenceNumber": "98123", "systemTraceAuditNumber": "1234"}
				case "/api/v3/confirmation/purchase":
					if tc.reversed {
						t.Fatal("reversed sale reached confirmation")
					}
					code = tc.wrapper
					result = map[string]any{"amount": tc.amount, "responseCode": "00", "retrievalReferenceNumber": tc.receipt, "systemTraceAuditNumber": "1234"}
				default:
					t.Fatal("unexpected bank operation")
				}
				b, err := json.Marshal(map[string]any{"responseCode": code, "status": true, "result": result})
				if err != nil {
					t.Fatal(err)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
			})}
			got, err := c.IranKishOutcome(context.Background(), cred, p, "ik123")
			if got != tc.want || (err == nil) != (tc.want != "") {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
