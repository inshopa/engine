package contracttest

import (
	"fmt"
	"testing"
)

// GatewayModes checks the wire and stored modes. Empty means admission must fail.
// Test means a provider test environment, not Cloud's local payment simulator.
func GatewayModes(t *testing.T, run func(*testing.T, string, bool) (wire, stored string)) {
	t.Helper()
	for _, tc := range []struct{ name, live, test string }{
		{"zibal", "zibal", "zibal_sandbox"}, {"zarinpal", "zarinpal", "zarinpal_sandbox"},
		{"saman", "", "mock"}, {"bale", "bale", "bale_test"}, {"snapppay", "snapppay", "snapppay_stage"},
		{"payping", "payping", ""}, {"parsian", "parsian", ""}, {"sadad", "sadad", ""}, {"pasargad", "pasargad", ""},
		{"irankish", "irankish", ""}, {"behpardakht", "behpardakht", ""}, {"digipay", "digipay", ""}, {"torobpay", "torobpay", ""},
	} {
		for _, test := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/test=%t", tc.name, test), func(t *testing.T) {
				want := tc.live
				if test {
					want = tc.test
				}
				wire, stored := run(t, tc.name, test)
				if wire != want || stored != want {
					t.Fatalf("wire=%q stored=%q want=%q", wire, stored, want)
				}
			})
		}
	}
}
