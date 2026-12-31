package management

import (
	"net/http/httptest"
	"testing"
)

func TestListPage(t *testing.T) {
	for _, tc := range []struct {
		query         string
		limit, offset int
	}{
		{"", 25, 0}, {"limit=-1&offset=-9", 25, 0}, {"limit=501&offset=2", 100, 2},
		{"limit=1&offset=5", 1, 5}, {"limit=x&offset=x", 25, 0},
		{"limit=9999999999999999999999&offset=9999999999999999999999", 25, 0},
	} {
		l, o := ListPage(httptest.NewRequest("GET", "/?"+tc.query, nil))
		if l != tc.limit || o != tc.offset {
			t.Errorf("%s returned %d %d", tc.query, l, o)
		}
	}
}
