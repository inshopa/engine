package reconcile

import (
	"errors"
	"testing"
)

func TestSelection(t *testing.T) {
	all := []Method{{"zibal", "zibal", "first"}, {"snapppay", "snapppay_stage", "second"}}
	for _, c := range []struct {
		n                 int
		request, id, code string
		status            int
	}{
		{0, "", "", "GATEWAY_NOT_READY", 409}, {1, "", "first", "", 0}, {2, "", "", "PAYMENT_METHOD_REQUIRED", 422}, {2, "snapppay", "second", "", 0}, {1, "snapppay", "", "GATEWAY_NOT_READY", 409},
	} {
		status := 0
		m, e := SelectMethod(all[:c.n], c.request, func(s int, code, key string) error { status = s; return errors.New(code) })
		if m.ID != c.id || status != c.status || (e == nil) != (c.code == "") || e != nil && e.Error() != c.code {
			t.Fatal(c, m, e, status)
		}
	}
}
