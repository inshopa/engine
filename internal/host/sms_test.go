package host

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"inshopa.ir/engine/providers/smsir"
)

func TestShopSMSProvider(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		valid       bool
	}{
		{"omitted", "", true},
		{"explicit", `"smsProvider":"smsir",`, true},
		{"unknown", `"smsProvider":"other",`, false},
		{"empty", `"smsProvider":"",`, false},
		{"null", `"smsProvider":null,`, false},
		{"number", `"smsProvider":1,`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"publicURL":"https://engine.example","shops":{"demo":{` + tc.field +
				`"key":"01234567890123456789012345678901","buyerAuth":"built-in","smsKey":"fixture","smsTemplate":10}}}`
			var cfg Config
			dec := json.NewDecoder(strings.NewReader(raw))
			dec.DisallowUnknownFields()
			err := dec.Decode(&cfg)
			var server *Server
			if err == nil {
				server, err = New(nil, cfg)
			}
			if !tc.valid {
				if !errors.Is(err, errSMSProvider) || !strings.Contains(err.Error(), "smsir") {
					t.Fatalf("expected smsProvider configuration error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			shop := server.Config.Shops["demo"]
			if shop.SMSProvider != "smsir" || shop.buyerMode() != "built-in" {
				t.Fatalf("unexpected OTP configuration: %q, %q", shop.SMSProvider, shop.buyerMode())
			}
			shop.SMSTemplate = 0
			if _, err := shop.sms(); !errors.Is(err, smsir.ErrInvalidConfiguration) {
				t.Fatalf("expected SMS.ir template validation, got %v", err)
			}
		})
	}
}
