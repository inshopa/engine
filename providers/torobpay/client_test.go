package torobpay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type responseFunc func(*http.Request) (*http.Response, error)

func (f responseFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStartOnlyIssuesEligibleBasket(t *testing.T) {
	for _, tc := range []struct {
		name, eligibility, token string
		wantCalls                int
		known                    bool
	}{
		{"ineligible", `{"successful":true,"response":{"eligible":false}}`, "", 2, true},
		{"eligibility unavailable", "", "", 2, true},
		{"unconfirmed token", `{"successful":true,"response":{"eligible":true}}`, "", 3, false},
		{"amount mismatch", `{"successful":true,"response":{"eligible":true}}`, `{"successful":true,"response":{"paymentToken":"t","paymentPageUrl":"https://cpg.torobpay.com/pay/t","amount":1}}`, 3, false},
		{"foreign redirect", `{"successful":true,"response":{"eligible":true}}`, `{"successful":true,"response":{"paymentToken":"t","paymentPageUrl":"https://torobpay.com.example.org/t","amount":12345}}`, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := Client{Transport: responseFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				var body string
				switch r.URL.Path {
				case "/api/online/v1/oauth/token":
					body = `{"access_token":"key"}`
				case "/api/online/offer/v1/eligible":
					body = tc.eligibility
				case "/api/online/payment/v1/token":
					body = tc.token
				default:
					t.Fatalf("unexpected endpoint %s", r.URL.Path)
				}
				if body == "" {
					return nil, errors.New("unavailable")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			token, redirect, err := client.Start(context.Background(), Credentials{}, Purchase{Amount: 12345})
			known := errors.Is(err, ErrRejected) || errors.Is(err, ErrNotStarted)
			if err == nil || calls != tc.wantCalls || known != tc.known || token != "" || redirect != "" {
				t.Fatalf("calls=%d known=%v err=%v", calls, known, err)
			}
		})
	}
}
