package smsir

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testKey     = "synthetic-smsir-key-for-tests"
	testPhone   = "+989120000000"
	testCode    = "001234"
	testSuccess = `{"status":1,"message":"accepted","data":{"messageId":1234567,"cost":1.0}}`
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	c, err := New(testKey, 879558)
	if err != nil {
		t.Fatal(err)
	}
	c.endpoint = s.URL + "/v1/send/verify"
	t.Cleanup(c.CloseIdleConnections)
	return c
}

func TestVerificationContract(t *testing.T) {
	var sends atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/send/verify" || r.URL.RawQuery != "" {
			t.Error("unexpected verification method or path")
		}
		if r.Header.Get("x-api-key") != testKey || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" {
			t.Error("unexpected verification headers")
		}
		if r.Header.Get("Idempotency-Key") != "" {
			t.Error("send must not enable transport retries")
		}
		var got map[string]any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error("invalid verification JSON")
		}
		if len(got) != 3 || got["Mobile"] != "9120000000" || got["TemplateId"] != float64(879558) {
			t.Error("unexpected mobile/template contract")
		}
		parameters, ok := got["Parameters"].([]any)
		if !ok || len(parameters) != 1 {
			t.Error("expected one template parameter")
		} else if parameter, ok := parameters[0].(map[string]any); !ok || len(parameter) != 2 || parameter["Name"] != "CODE" || parameter["Value"] != testCode {
			t.Error("expected exact CODE parameter with preserved leading zeros")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, testSuccess)
	})
	if err := c.Send(context.Background(), testPhone, testCode); err != nil {
		t.Fatal(err)
	}
	if sends.Load() != 1 {
		t.Fatalf("expected one send, got %d", sends.Load())
	}
}

func TestConstructorValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  string
		id   int
	}{
		{"missing key", "", 879558},
		{"leading whitespace", " key", 879558},
		{"trailing whitespace", "key ", 879558},
		{"header injection", "key\r\nx-extra:value", 879558},
		{"control character", "key\x00value", 879558},
		{"missing template", testKey, 0},
		{"negative template", testKey, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if c, err := New(tc.key, tc.id); c != nil || !errors.Is(err, ErrInvalidConfiguration) {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
	c, err := New(testKey, 879558)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	if c.endpoint != "https://api.sms.ir/v1/send/verify" || c.timeout != 10*time.Second || c.http.CheckRedirect == nil {
		t.Fatal("unsafe provider defaults")
	}
	transport, ok := c.http.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig != nil && transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("normal certificate verification is required")
	}
}

func TestInvalidSendDoesNotCallProvider(t *testing.T) {
	c := testClient(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid send reached provider") })
	for _, tc := range []struct {
		name, phone, code string
		want              error
	}{
		{"empty phone", "", testCode, ErrInvalidRecipient},
		{"domestic raw phone", "09120000000", testCode, ErrInvalidRecipient},
		{"wrong country", "+449120000000", testCode, ErrInvalidRecipient},
		{"nonmobile", "+988120000000", testCode, ErrInvalidRecipient},
		{"nondigit phone", "+98912000000x", testCode, ErrInvalidRecipient},
		{"short phone", "+98912000000", testCode, ErrInvalidRecipient},
		{"long phone", "+9891200000000", testCode, ErrInvalidRecipient},
		{"empty code", testPhone, "", ErrInvalidCode},
		{"short code", testPhone, "12345", ErrInvalidCode},
		{"long code", testPhone, "1234567", ErrInvalidCode},
		{"nondigit code", testPhone, "12345x", ErrInvalidCode},
		{"nonascii code", testPhone, "\u06f1\u06f2\u06f3\u06f4\u06f5\u06f6", ErrInvalidCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := c.Send(context.Background(), tc.phone, tc.code); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
	var zero Client
	if !errors.Is(zero.Send(context.Background(), testPhone, testCode), ErrInvalidConfiguration) {
		t.Fatal("zero-value client accepted")
	}
}

func TestProviderFailuresAreBoundedAndRedacted(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"bad request", 400, testKey + testPhone + testCode, ErrRejected},
		{"unauthorized", 401, testKey, ErrRejected},
		{"forbidden", 403, testKey, ErrRejected},
		{"rate limited", 429, testCode, ErrRejected},
		{"server error", 500, testPhone, ErrRejected},
		{"empty success", 200, "", ErrResponse},
		{"invalid json", 200, testKey, ErrResponse},
		{"trailing json", 200, testSuccess + `{}`, ErrResponse},
		{"oversized response", 200, strings.Repeat(" ", maxResponseBytes) + testSuccess, ErrResponse},
		{"zero status", 200, `{"status":0,"data":{"messageId":1}}`, ErrRejected},
		{"rejected status", 200, `{"status":109,"message":"` + testKey + `","data":null}`, ErrRejected},
		{"missing data", 200, `{"status":1}`, ErrResponse},
		{"null data", 200, `{"status":1,"data":null}`, ErrResponse},
		{"missing id", 200, `{"status":1,"data":{}}`, ErrResponse},
		{"zero id", 200, `{"status":1,"data":{"messageId":0}}`, ErrResponse},
		{"negative id", 200, `{"status":1,"data":{"messageId":-1}}`, ErrResponse},
		{"invalid id", 200, `{"status":1,"data":{"messageId":"123"}}`, ErrResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sends atomic.Int32
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				sends.Add(1)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			err := c.Send(context.Background(), testPhone, testCode)
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			assertRedacted(t, err)
			if sends.Load() != 1 {
				t.Fatalf("failed send retried: %d attempts", sends.Load())
			}
		})
	}
}

func TestRedirectDoesNotForwardKeyOrReplaySend(t *testing.T) {
	var followed atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Add(1)
		io.WriteString(w, testSuccess)
	}))
	defer target.Close()
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	if err := c.Send(context.Background(), testPhone, testCode); !errors.Is(err, ErrRejected) {
		t.Fatalf("redirect accepted: %v", err)
	}
	if followed.Load() != 0 {
		t.Fatal("redirect forwarded verification credentials")
	}
}

func TestCanceledContextDoesNotCallProvider(t *testing.T) {
	c := testClient(t, func(http.ResponseWriter, *http.Request) { t.Error("canceled send reached provider") })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Send(ctx, testPhone, testCode); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestInFlightCancellationAndDeadline(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		cancel  bool
		want    error
	}{
		{"caller cancellation", operationTimeout, true, context.Canceled},
		{"operation deadline", 20 * time.Millisecond, false, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				close(started)
				select {
				case <-r.Context().Done():
				case <-release:
				}
			})
			defer close(release)
			c.timeout = tc.timeout
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				go func() { <-started; cancel() }()
			}
			if err := c.Send(ctx, testPhone, testCode); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTransportDiagnosticsAreNotExposed(t *testing.T) {
	c, err := New(testKey, 879558)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	var sends int
	c.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sends++
		if r.GetBody != nil {
			t.Error("verification body must not be replayable")
		}
		return nil, errors.New(testKey + testPhone + testCode)
	})
	err = c.Send(context.Background(), testPhone, testCode)
	if !errors.Is(err, ErrUnavailable) || sends != 1 {
		t.Fatalf("transport failure not retained safely: %v; attempts %d", err, sends)
	}
	assertRedacted(t, err)
}

func TestUntrustedProviderCertificateIsRejected(t *testing.T) {
	var sends atomic.Int32
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		io.WriteString(w, testSuccess)
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	c, err := New(testKey, 879558)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	c.endpoint = s.URL + "/v1/send/verify"
	err = c.Send(context.Background(), testPhone, testCode)
	if !errors.Is(err, ErrUnavailable) || sends.Load() != 0 {
		t.Fatal("untrusted certificate accepted")
	}
	assertRedacted(t, err)
}

func TestResponseBodyDeadline(t *testing.T) {
	release := make(chan struct{})
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":1,`)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	defer close(release)
	c.timeout = 50 * time.Millisecond
	if err := c.Send(context.Background(), testPhone, testCode); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("response body escaped deadline: %v", err)
	}
}

func assertRedacted(t *testing.T, err error) {
	t.Helper()
	for _, secret := range []string{testKey, testPhone, testCode} {
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Error("error contains sensitive verification data")
		}
	}
}

func TestInvitationTemplateParameters(t *testing.T) {
	const link = "https://example.test/dashboard"
	for _, name := range []string{"", "LINK"} {
		t.Run("parameter_"+name, func(t *testing.T) {
			var calls atomic.Int32
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var payload struct {
					TemplateID int
					Parameters []struct{ Name, Value string }
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if payload.TemplateID != 879558 || payload.Parameters == nil {
					t.Error("missing invitation template or parameters")
				}
				if name == "" && len(payload.Parameters) != 0 {
					t.Error("unexpected parameter")
				}
				if name != "" && (len(payload.Parameters) != 1 || payload.Parameters[0].Name != name || payload.Parameters[0].Value != link) {
					t.Error("wrong invitation parameter")
				}
				io.WriteString(w, testSuccess)
			})
			if err := client.SendInvitation(context.Background(), testPhone, name, link); err != nil {
				t.Fatal(err)
			}
			if calls.Load() != 1 {
				t.Fatal("expected exactly one provider request")
			}
		})
	}
}
