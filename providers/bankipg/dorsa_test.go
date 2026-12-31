package bankipg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type dorsaTransport func(*http.Request) (*http.Response, error)

func (f dorsaTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDorsaEvidence(t *testing.T) {
	merchant := DorsaCredential{Username: "seller", Password: "fixture", Terminal: 27, Cluster: "nvcservice"}
	p := Payment{Amount: 210000, OrderID: 71, Callback: "https://shop.example/payments/attempt/return"}
	for _, tc := range []struct {
		name, status, token, confirm, want string
		confirmCalls                       int
	}{
		{"confirmed purchase", "0", "saved", `{"resultCode":0,"data":{"invoice":"71","amount":210000,"referenceNumber":"421"}}`, "success", 1},
		{"confirmation amount mismatch", "0", "saved", `{"resultCode":0,"data":{"invoice":"71","amount":210001,"referenceNumber":"421"}}`, "", 1},
		{"foreign token", "13029", "another", "", "", 0},
		{"awaiting settlement", "13034", "saved", "", "", 0},
		{"reversed payment", "13033", "saved", "", "failed", 0},
		{"failed payment", "13025", "saved", "", "failed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := Client{Transport: dorsaTransport(func(r *http.Request) (*http.Response, error) {
				var reply string
				switch r.URL.Path {
				case "/nvcservice/token/getToken":
					reply = `{"resultCode":0,"token":"access-token"}`
				case "/nvcservice/api/payment/payment-inquiry":
					reply = fmt.Sprintf(`{"resultCode":0,"data":{"invoice":"71","url":%q,"amount":210000,"referenceNumber":"421","status":%s}}`, tc.token, tc.status)
				case "/nvcservice/api/payment/confirm-transactions":
					calls++
					reply = tc.confirm
				default:
					t.Fatal(r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})}
			outcome, err := c.DorsaOutcome(context.Background(), merchant, p, "saved")
			if err != nil || outcome != tc.want || calls != tc.confirmCalls {
				t.Fatalf("outcome=%q err=%v confirms=%d", outcome, err, calls)
			}
		})
	}
}

func TestDorsaPurchaseRedirectBinding(t *testing.T) {
	merchant := DorsaCredential{Username: "seller", Password: "fixture", Terminal: 27, Cluster: "dorsa1"}
	c := Client{Transport: dorsaTransport(func(r *http.Request) (*http.Response, error) {
		reply := `{"resultCode":0,"token":"bearer"}`
		if strings.HasSuffix(r.URL.Path, "/purchase") {
			reply = `{"resultCode":0,"data":{"urlId":"abc","url":"https://other.example/abc"}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	p := Payment{Amount: 10000, OrderID: 11, Callback: "https://shop.example/payments/attempt/return"}
	token, err := c.DorsaRequest(context.Background(), merchant, p, "09120000000")
	if err == nil || errors.Is(err, ErrRejected) || token != "" {
		t.Fatal("untrusted redirect must leave initiation unresolved")
	}
}

func TestDorsaLoginFailure(t *testing.T) {
	calls := 0
	c := Client{Transport: dorsaTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if !strings.HasSuffix(r.URL.Path, "/token/getToken") {
			t.Fatal("purchase after failed login")
		}
		return nil, context.DeadlineExceeded
	})}
	_, err := c.DorsaRequest(t.Context(), DorsaCredential{Username: "seller", Password: "fixture", Terminal: 27, Cluster: "dorsa1"}, Payment{OrderID: 11, Amount: 10000, Callback: "https://shop.example/return"}, "09120000000")
	if !errors.Is(err, ErrNotStarted) || errors.Is(err, ErrRejected) || calls != 1 {
		t.Fatal(calls, err)
	}
}
