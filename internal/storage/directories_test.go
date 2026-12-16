package storage

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEntryNames(t *testing.T) {
	root := t.TempDir()
	catalog, err := Open(root, "", "example")
	if err != nil {
		t.Fatal(err)
	}
	// The full key can exceed the filesystem's limit for a single name.
	prefix := "app/" + strings.Repeat("я", 124) + "/settings/"
	keys := []string{".claude/commands", "app/config", "app／config", "app%EF%BC%8Fconfig", prefix + "a", prefix + "b"}
	for _, key := range keys {
		path, err := catalog.SnapshotPath("default", key, true)
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(root, "default", "example", "v2", "entries", key, ".stowaway", filepath.Base(key))
		if path != want {
			t.Fatalf("%q became %q, want %q", key, path, want)
		}
		if err := catalog.PublishEntry("default", key, "", func(dest string) error {
			return os.WriteFile(dest, []byte(key), 0600)
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := catalog.Keys("default")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(keys)
	if !slices.Equal(got, keys) {
		t.Fatalf("inventory keys %q, want %q", got, keys)
	}
}
