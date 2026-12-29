package producttext

import (
	"strings"
	"testing"
)

func TestExcerpts(t *testing.T) {
	if got := Card("", strings.Repeat("😀", 91)); got != strings.Repeat("😀", 89)+"…" {
		t.Fatal(got)
	}
	if got := Plain("manual", "## content"); got != "manual" {
		t.Fatal(got)
	}
	if got := Plain("", "## Title\n\n> **Body**\n- [info](https://example.test)\n\n![image](https://example.test/x)"); got != "Title Body info" {
		t.Fatal(got)
	}
}
