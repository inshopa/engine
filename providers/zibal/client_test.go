package zibal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testMerchant = "private-merchant-fixture"

func expectedPayment() Payment {
	return Payment{Merchant: testMerchant, TrackID: 9007199254740993, AmountIRR: 160000, OrderID: "attempt-fixture"}
}

func clientFor(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	client, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	client.endpoint = server.URL
	client.http.Transport = server.Client().Transport
	t.Cleanup(client.CloseIdleConnections)
	return client
}

func paidBody(amount int64, order string) string {
	return fmt.Sprintf(`{"result":100,"status":1,"amount":%d,"orderId":%q,"refNumber":123456789012345,"paidAt":"2026-10-26T14:18:21.742","verifiedAt":"2026-10-26T14:18:22.742"}`, amount, order)
}

func checkPaymentRequest(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" || r.Header.Get("Idempotency-Key") != "" {
		t.Error("unexpected provider request method or headers")
	}
	var payload struct {
		Merchant string `json:"merchant"`
		TrackID  int64  `json:"trackId"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil || payload.Merchant != testMerchant || payload.TrackID != expectedPayment().TrackID {
		t.Error("merchant/reference did not match the original payment")
	}
}

func TestRequestContract(t *testing.T) {
	var calls atomic.Int32
	client := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/request" || r.Method != http.MethodPost || r.Header.Get("Idempotency-Key") != "" {
			t.Error("unexpected initiation route or retry header")
		}
		var payload struct {
			Merchant    string `json:"merchant"`
			Amount      int64  `json:"amount"`
			CallbackURL string `json:"callbackUrl"`
			OrderID     string `json:"orderId"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || payload.Merchant != "zibal" || payload.Amount != 160000 || payload.CallbackURL != "https://shop.example/payments/attempt/return" || payload.OrderID != "attempt-fixture" {
			t.Error("unexpected normal IPG request payload")
		}
		io.WriteString(w, `{"result":100,"trackId":9007199254740993,"message":"success"}`)
	})
	client.sandbox = true
	out, err := client.Request(context.Background(), RequestInput{Merchant: "zibal", AmountIRR: 160000, CallbackURL: "https://shop.example/payments/attempt/return", OrderID: "attempt-fixture"})
	if err != nil || out.State != StatePending || out.Result != 100 || out.TrackID != 9007199254740993 || calls.Load() != 1 {
		t.Fatalf("request result: %+v, %v; calls=%d", out, err, calls.Load())
	}
	payURL, err := PaymentURL(out.TrackID)
	if err != nil || payURL != "https://gateway.zibal.ir/start/9007199254740993" {
		t.Fatal("payment URL did not preserve the exact fixed-origin reference")
	}
}

func TestRequestRejectionsAndUncertainResponses(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		state      State
		wantErr    error
	}{
		{"merchant rejection", `{"result":104}`, StateRejected, nil},
		{"IP restriction", `{"result":115}`, StateRejected, nil},
		{"111 is request split mismatch", `{"result":111}`, StateRejected, nil},
		{"unrecognized result", `{"result":999}`, StateUnknown, nil},
		{"201 is not request idempotency", `{"result":201}`, StateUnknown, nil},
		{"missing reference", `{"result":100}`, StateUnknown, ErrResponse},
		{"invalid reference", `{"result":100,"trackId":-1}`, StateUnknown, ErrResponse},
		{"fractional reference", `{"result":100,"trackId":1.5}`, StateUnknown, ErrResponse},
		{"missing result", `{"trackId":123}`, StateUnknown, ErrResponse},
		{"trailing JSON", `{"result":100,"trackId":123} {}`, StateUnknown, ErrResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.WriteString(w, tc.body)
			})
			out, err := client.Request(context.Background(), RequestInput{Merchant: testMerchant, AmountIRR: 160000, CallbackURL: "https://shop.example/return", OrderID: "attempt-fixture"})
			if !errors.Is(err, tc.wantErr) || out.State != tc.state || calls.Load() != 1 {
				t.Fatalf("result=%+v err=%v calls=%d", out, err, calls.Load())
			}
		})
	}
}

func TestVerifyRequiresMatchedProviderEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, verify, inquiry string
		want                  State
	}{
		{"first verify", paidBody(160000, "attempt-fixture"), "", StateVerified},
		{"201 then inquiry", `{"result":201}`, paidBody(160000, "attempt-fixture"), StateVerified},
		{"wrong amount", paidBody(160001, "attempt-fixture"), "", StateUnknown},
		{"wrong order", paidBody(160000, "another-attempt"), "", StateUnknown},
		{"201 wrong amount", `{"result":201}`, paidBody(160001, "attempt-fixture"), StateUnknown},
		{"201 wrong order", `{"result":201}`, paidBody(160000, "another-attempt"), StateUnknown},
		{"201 report failure", `{"result":201}`, `{"result":100,"status":3}`, StateUnknown},
		{"201 no proof", `{"result":201}`, `{"result":100,"status":1}`, StateUnknown},
		{"missing bank reference", `{"result":100,"status":1,"amount":160000,"orderId":"attempt-fixture"}`, "", StateUnknown},
		{"missing amount", `{"result":100,"status":1,"orderId":"attempt-fixture","refNumber":12}`, "", StateUnknown},
		{"mismatched echoed track", `{"result":100,"status":1,"amount":160000,"orderId":"attempt-fixture","refNumber":12,"trackId":3}`, "", StateUnknown},
		{"111 is not already verified", `{"result":111}`, "", StateUnknown},
		{"202 waiting", `{"result":202,"status":-1}`, "", StatePending},
		{"202 unverified", `{"result":202,"status":2}`, "", StatePending},
		{"202 cancelled", `{"result":202,"status":3}`, "", StateFailed},
		{"202 absent status", `{"result":202}`, "", StateUnknown},
		{"contradictory verify success", `{"result":100,"status":3}`, "", StateUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
				call := calls.Add(1)
				checkPaymentRequest(t, r)
				if call == 1 && r.URL.Path == "/v1/verify" {
					io.WriteString(w, tc.verify)
				} else if call == 2 && tc.inquiry != "" && r.URL.Path == "/v1/inquiry" {
					io.WriteString(w, tc.inquiry)
				} else {
					t.Error("unexpected extra provider call")
					w.WriteHeader(http.StatusInternalServerError)
				}
			})
			out, err := client.Verify(context.Background(), expectedPayment())
			wantCalls := int32(1)
			if tc.inquiry != "" {
				wantCalls = 2
			}
			if err != nil || out.State != tc.want || calls.Load() != wantCalls {
				t.Fatalf("evidence=%+v err=%v calls=%d", out, err, calls.Load())
			}
			if tc.inquiry != "" && (out.VerifyResult != 201 || out.Source != "inquiry") {
				t.Fatal("already-verified provenance was lost")
			}
		})
	}
}

func TestInquiryPreservesUnverifiedAndExceptionalStates(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   State
	}{
		{-1, StatePending}, {-2, StateUnknown}, {1, StateVerified}, {2, StatePending}, {3, StateFailed},
		{4, StateFailed}, {12, StateFailed}, {15, StateUnknown}, {16, StateUnknown}, {18, StateUnknown}, {21, StateFailed}, {999, StateUnknown},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			client := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
				checkPaymentRequest(t, r)
				if r.URL.Path != "/v1/inquiry" {
					t.Error("unexpected report route")
				}
				fmt.Fprintf(w, `{"result":100,"status":%d,"amount":160000,"orderId":"attempt-fixture","refNumber":12}`, tc.status)
			})
			out, err := client.Inquiry(context.Background(), expectedPayment())
			if err != nil || out.State != tc.want || !out.StatusKnown || out.Status != tc.status {
				t.Fatalf("evidence=%+v err=%v", out, err)
			}
		})
	}
}

func TestRedirectHTTPErrorAndBodyBounds(t *testing.T) {
	var forwarded atomic.Int32
	destination := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer destination.Close()
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"redirect", http.StatusTemporaryRedirect, "", ErrUnavailable},
		{"server error", http.StatusServiceUnavailable, testMerchant, ErrUnavailable},
		{"oversized", http.StatusOK, strings.Repeat("x", maxResponseBytes+1), ErrResponse},
		{"malformed", http.StatusOK, `{"result":`, ErrResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Location", destination.URL)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			out, err := client.Request(context.Background(), RequestInput{Merchant: testMerchant, AmountIRR: 160000, CallbackURL: "https://shop.example/return", OrderID: "attempt-fixture"})
			if !errors.Is(err, tc.want) || out.State != StateUnknown || calls.Load() != 1 || forwarded.Load() != 0 || strings.Contains(err.Error(), testMerchant) {
				t.Fatalf("unexpected transport outcome=%+v err=%v calls=%d", out, err, calls.Load())
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNoTransportReplayAndRedactedErrors(t *testing.T) {
	client, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	var calls atomic.Int32
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.GetBody != nil || r.Header.Get("Idempotency-Key") != "" {
			t.Error("initiation must not advertise replayability")
		}
		return nil, errors.New("transport contains " + testMerchant)
	})
	out, err := client.Request(context.Background(), RequestInput{Merchant: testMerchant, AmountIRR: 160000, CallbackURL: "https://shop.example/return", OrderID: "attempt-fixture"})
	if !errors.Is(err, ErrUnavailable) || out.State != StateUnknown || calls.Load() != 1 || strings.Contains(err.Error(), testMerchant) {
		t.Fatalf("uncertain initiation was retried or disclosed: %+v %v", out, err)
	}
}

func TestTimeoutCancellationAndTLS(t *testing.T) {
	client := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(300 * time.Millisecond):
		}
	})
	client.timeout = 20 * time.Millisecond
	out, err := client.Inquiry(context.Background(), expectedPayment())
	if !errors.Is(err, context.DeadlineExceeded) || out.State != StateUnknown {
		t.Fatalf("timeout: %+v %v", out, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = client.Verify(ctx, expectedPayment()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}

	untrusted := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, paidBody(160000, "attempt-fixture")) }))
	untrusted.Config.ErrorLog = log.New(io.Discard, "", 0)
	untrusted.StartTLS()
	defer untrusted.Close()
	secure, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer secure.CloseIdleConnections()
	secure.endpoint = untrusted.URL
	if _, err = secure.Inquiry(context.Background(), expectedPayment()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("untrusted TLS was accepted: %v", err)
	}
}

func TestValidationAndExplicitSandbox(t *testing.T) {
	for _, timeout := range []time.Duration{-1, 21 * time.Second} {
		if _, err := New(Config{Timeout: timeout}); !errors.Is(err, ErrConfiguration) {
			t.Error("invalid timeout accepted")
		}
	}
	for _, sandbox := range []bool{false, true} {
		client, err := New(Config{Sandbox: sandbox})
		if err != nil {
			t.Fatal(err)
		}
		defer client.CloseIdleConnections()
		bad := "zibal"
		if sandbox {
			bad = testMerchant
		}
		if err := client.validMerchant(bad); !errors.Is(err, ErrInput) {
			t.Error("sandbox/live merchant mixing accepted")
		}
		good := testMerchant
		if sandbox {
			good = "zibal"
		}
		if err := client.validMerchant(good); err != nil {
			t.Error("correct merchant mode rejected")
		}
	}
	client, _ := New(Config{})
	defer client.CloseIdleConnections()
	for _, change := range []func(*Payment){
		func(p *Payment) { p.Merchant = " " + testMerchant },
		func(p *Payment) { p.Merchant = "merchant\nsecret" },
		func(p *Payment) { p.TrackID = 0 },
		func(p *Payment) { p.AmountIRR = 0 },
		func(p *Payment) { p.OrderID = "" },
	} {
		p := expectedPayment()
		change(&p)
		if _, err := client.Verify(context.Background(), p); !errors.Is(err, ErrInput) {
			t.Errorf("invalid payment accepted: %v", err)
		}
	}
	for _, callback := range []string{"file:///tmp/return", "https://user:password@shop.example/return", "https://shop.example/return#fragment"} {
		if _, err := client.Request(context.Background(), RequestInput{Merchant: testMerchant, AmountIRR: 160000, CallbackURL: callback, OrderID: "attempt-fixture"}); !errors.Is(err, ErrInput) {
			t.Error("invalid callback accepted")
		}
	}
	if _, err := PaymentURL(0); !errors.Is(err, ErrInput) {
		t.Error("missing track ID produced a payment URL")
	}
}

func TestMatchesReference(t *testing.T) {
	p := Payment{TrackID: 47, AmountIRR: 10000, OrderID: "a"}
	v := Evidence{TrackID: p.TrackID, AmountIRR: p.AmountIRR, OrderID: p.OrderID, Result: 100, StatusKnown: true, Status: 2, State: StatePending}
	if !v.MatchesReference(p, false) || v.MatchesReference(p, true) {
		t.Fatal("unverified payment allowed for manual binding")
	}
	v.Status, v.State = 1, StateVerified
	if !v.MatchesReference(p, true) {
		t.Fatal("verified payment rejected")
	}
	for _, bad := range []Payment{{TrackID: 48, AmountIRR: 10000, OrderID: "a"}, {TrackID: 47, AmountIRR: 10001, OrderID: "a"}, {TrackID: 47, AmountIRR: 10000, OrderID: "b"}} {
		if v.MatchesReference(bad, false) {
			t.Fatal("mismatched payment bound")
		}
	}
}
