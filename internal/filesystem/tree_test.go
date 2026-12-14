package filesystem

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

var policy PathPolicy

func writeTree(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, "nested", "empty"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "nested", "command"), []byte(text), 0750); err != nil {
		t.Fatal(err)
	}
	return versionOfTree(t, path)
}

func versionOfTree(t *testing.T, path string) string {
	t.Helper()
	v, err := policy.TreeVersion(path, false)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDirectoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	work, snap := filepath.Join(dir, "work"), filepath.Join(dir, "snap")
	want := writeTree(t, work, "initial")
	err := policy.PublishTree(work, snap, want, "", false, func() error {
		return policy.InstallTree(work, snap, want, want, false)
	})
	if err != nil || !PointsTo(work, snap) {
		t.Fatalf("link: %v", err)
	}
	if versionOfTree(t, snap) != want {
		t.Fatal("snapshot differs from original")
	}
	if err := policy.MaterializeTree(work, snap, snap); err != nil {
		t.Fatal(err)
	}
	if err := policy.ForgetTree(snap, want, false); err != nil {
		t.Fatal(err)
	}
	if versionOfTree(t, work) != want {
		t.Fatal("local copy changed after forgetting the snapshot")
	}
	if err := os.Chmod(filepath.Join(work, "nested", "command"), 0600); err != nil {
		t.Fatal(err)
	}
	if versionOfTree(t, work) == want {
		t.Fatal("missed permission change")
	}
}

func TestNestedSymlinkProtection(t *testing.T) {
	base := t.TempDir()
	work, snap, target := filepath.Join(base, "work"), filepath.Join(base, "snap"), filepath.Join(base, "other")
	stale := writeTree(t, work, "local")
	writeTree(t, snap, "shared")
	external := writeTree(t, target, "protected")
	link := filepath.Join(work, "nested", "alias")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := policy.InstallTree(work, snap, stale, versionOfTree(t, snap), false); !errors.Is(err, ErrTreeSymlink) {
		t.Fatalf("unexpected result for changed local tree: %v", err)
	}
	entries, _, err := policy.TreeEntries(work)
	if err != nil || entries["nested/alias"].Digest != target {
		t.Fatalf("link text not captured: %v", err)
	}
	if _, ok := entries["nested/alias/nested"]; ok {
		t.Fatal("diff traversed symlink")
	}
	allowed, err := policy.TreeVersion(work, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.ReplaceTree(work, snap, allowed, versionOfTree(t, snap), true); !errors.Is(err, ErrTreeSymlink) {
		t.Fatalf("copied tree containing a link: %v", err)
	}
	if err := policy.ForgetTree(work, allowed, false); !errors.Is(err, ErrTreeSymlink) || !PointsTo(link, target) {
		t.Fatalf("unprotected removal: %v", err)
	}
	if err := policy.InstallTree(work, snap, allowed, versionOfTree(t, snap), true); err != nil {
		t.Fatal(err)
	}
	if !PointsTo(work, snap) || versionOfTree(t, target) != external {
		t.Fatal("did not replace only the local directory")
	}
}

func TestPublishTreePreservesConcurrentEdits(t *testing.T) {
	base := t.TempDir()
	work, snap := filepath.Join(base, "work"), filepath.Join(base, "snap")
	local := writeTree(t, work, "local")
	old := writeTree(t, snap, "shared")
	var edited string
	err := policy.PublishTree(work, snap, local, old, false, func() error {
		edited = writeTree(t, work, "new edit")
		return policy.InstallTree(work, snap, local, local, false)
	})
	if err == nil || versionOfTree(t, work) != edited || versionOfTree(t, snap) != old {
		t.Fatalf("failed to restore both versions: %v", err)
	}
	err = policy.PublishTree(work, snap, edited, old, false, func() error {
		edited = writeTree(t, snap, "different working copy")
		return errors.New("connection failed")
	})
	if err == nil || versionOfTree(t, snap) != edited {
		t.Fatalf("rollback destroyed the new snapshot: %v", err)
	}
	retained, _ := filepath.Glob(filepath.Join(base, ".stowaway-*", "entry"))
	if len(retained) != 1 || versionOfTree(t, retained[0]) != old {
		t.Fatal("missing previous snapshot")
	}
}

func TestTreeRejectsSpecialFilesAndNestedMetadata(t *testing.T) {
	root := t.TempDir()
	if err := unix.Mkfifo(filepath.Join(root, "pipe"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := policy.TreeVersion(root, true); err == nil {
		t.Fatal("accepted a named pipe")
	}
	for _, name := range []string{".git", ".stowaway"} {
		tree := t.TempDir()
		if err := os.Mkdir(filepath.Join(tree, name), 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := policy.TreeVersion(tree, false); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
}

func TestTreeReadOnlyDirectory(t *testing.T) {
	base := t.TempDir()
	work, snap := filepath.Join(base, "work"), filepath.Join(base, "snap")
	writeTree(t, work, "initial")
	if err := os.Chmod(filepath.Join(work, "nested"), 0555); err != nil {
		t.Fatal(err)
	}
	version := versionOfTree(t, work)
	if err := CopyTree(work, snap); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				os.Chmod(path, 0700)
			}
			return nil
		})
	})
	if err := policy.InstallTree(work, snap, version, version, false); err != nil {
		t.Fatal(err)
	}
	if versionOfTree(t, snap) != version {
		t.Fatal("snapshot permissions changed")
	}
	if err := policy.ForgetTree(snap, version, false); err != nil {
		t.Fatal(err)
	}
}
