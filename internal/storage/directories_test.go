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
		want := filepath.Join(root, "default", "example", "shared", key, ".stowaway", filepath.Base(key))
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

// A worktree that was offline during conversion may still point to the
// previous layout. Publishing a child must not create that target's parent.
func TestOldLinkCannotPopulateSharedTree(t *testing.T) {
	p, err := Open(t.TempDir(), "", "project")
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(t.TempDir(), "config")
	if err := os.Symlink(filepath.Join(p.projectRoot("default"), "entries", "config", "file"), old); err != nil {
		t.Fatal(err)
	}
	if err := p.PublishEntry("default", "config/item", "", func(dest string) error {
		return os.WriteFile(dest, []byte("shared"), 0600)
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("unexpected"), 0600); !os.IsNotExist(err) {
		t.Fatalf("write through stale link returned %v, want ENOENT", err)
	}
	keys, err := p.Keys("default")
	if err != nil || !slices.Equal(keys, []string{"config/item"}) {
		t.Fatalf("inventory after stale write: %v, %v", keys, err)
	}
}
