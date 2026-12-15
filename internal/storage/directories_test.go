package storage

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDirectoryNames(t *testing.T) {
	for key, want := range map[string]string{
		".claude/commands":   "／.claude／commands",
		"app/config":         "app／config",
		"app／config":         "app%EF%BC%8Fconfig",
		"app%EF%BC%8Fconfig": "app%25EF%25BC%258Fconfig",
	} {
		if got := directoryName(key); got != want {
			t.Errorf("%q became %q, want %q", key, got, want)
		}
	}
	prefix := "app/" + strings.Repeat("я", 120) + "/settings/"
	a, b := directoryName(prefix+"a"), directoryName(prefix+"b")
	if a == b || len(a) > 255 || !utf8.ValidString(a) || !strings.HasPrefix(a, "app／я") || directoryName(a) == a {
		t.Fatalf("ambiguous or invalid long names: %q, %q", a, b)
	}
}
