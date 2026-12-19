package zarinpal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSandboxPayment(t *testing.T) {
	const merchant = "00000000-0000-0000-0000-000000000001"
	authority := "S" + strings.Repeat("1", 35)
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != "POST" || body["merchant_id"] != merchant {
			t.Errorf("invalid request envelope")
		}
		switch r.URL.Path {
		case "/pg/v4/payment/request.json":
			metadata, _ := body["metadata"].(map[string]any)
			if body["amount"] != float64(20000) || body["currency"] != "IRR" || metadata["order_id"] != "attempt-1" || body["callback_url"] != "https://shop.example/return" {
				t.Errorf("incorrect payment request")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"code": 100, "authority": authority}, "errors": []string{}})
		case "/pg/v4/payment/inquiry.json":
			if body["authority"] != authority {
				t.Error("wrong inquiry authority")
			}
			_, _ = w.Write([]byte(`{"data":{"code":100,"status":"PAID"},"errors":[]}`))
		case "/pg/v4/payment/verify.json":
			if body["amount"] != float64(20000) || body["authority"] != authority {
				t.Error("incorrect verification")
			}
			_, _ = w.Write([]byte(`{"data":{"code":101,"ref_id":7654321},"errors":[]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := New(true)
	client.origin = server.URL
	start, err := client.Request(ctx, merchant, 20000, "https://shop.example/return", "attempt-1")
	if err != nil || start.Authority != authority {
		t.Fatalf("request failed: %v", err)
	}
	inquiry, err := client.Inquiry(ctx, merchant, authority)
	if err != nil || inquiry.Status != "PAID" {
		t.Fatalf("inquiry failed: %v", err)
	}
	verify, err := client.Verify(ctx, merchant, authority, 20000)
	if err != nil || verify.Code != 101 || verify.ReferenceID != 7654321 {
		t.Fatalf("verification failed: %v", err)
	}
	if _, err := New(false).RedirectURL(authority); !errors.Is(err, ErrInput) {
		t.Error("live redirect accepted sandbox authority")
	}
}

func TestRequestResponseBoundaries(t *testing.T) {
	for _, test := range []struct {
		name     string
		httpCode int
		body     string
		code     int
		err      error
	}{
		{"rejected", 422, `{"data":[],"errors":{"code":-14}}`, -14, nil},
		{"server failure", 503, `{"errors":{"code":-14}}`, 0, ErrUnavailable},
		{"missing authority", 200, `{"data":{"code":100},"errors":[]}`, 0, ErrResponse},
		{"wrong environment", 200, `{"data":{"code":100,"authority":"A000000000000000000000000000xpgr85j5"}}`, 0, ErrResponse},
		{"malformed", 200, `{"data":`, 0, ErrResponse},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.httpCode)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			c := New(true)
			c.origin = server.URL
			result, err := c.Request(context.Background(), "00000000-0000-0000-0000-000000000001", 20000, "https://shop.example/return", "attempt-1")
			if !errors.Is(err, test.err) || result.Code != test.code {
				t.Fatalf("code=%d err=%v", result.Code, err)
			}
		})
	}
}
