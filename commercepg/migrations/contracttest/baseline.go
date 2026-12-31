// Package contracttest checks both hosts against the same pre-launch schema.
package contracttest

import (
	"regexp"
	"strings"
	"testing"

	"inshopa.ir/engine/commercepg/migrations"
)

// Baseline checks the actual SQL consumed by the host. Include IF NOT EXISTS
// definitions since replay alone would silently accept such duplicates.
func Baseline(t *testing.T, sql string) {
	t.Helper()
	shared := migrations.Baseline()
	if strings.Count(sql, shared) != 1 {
		t.Fatal("expected exactly one embedded commerce baseline")
	}
	declarations := regexp.MustCompile(`(?im)^\s*CREATE\s+(?:UNIQUE\s+)?(?:TABLE|INDEX|SEQUENCE)\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:(?:engine|public)\.)?"?([a-z0-9_]+)`)
	names := map[string]bool{}
	for _, match := range declarations.FindAllStringSubmatch(shared, -1) {
		names[strings.ToLower(match[1])] = true
	}
	if len(names) == 0 {
		t.Fatal("no commerce objects found")
	}
	for _, match := range declarations.FindAllStringSubmatch(strings.Replace(sql, shared, "", 1), -1) {
		if names[strings.ToLower(match[1])] {
			t.Errorf("host redefines commerce object %s", match[1])
		}
	}
}
