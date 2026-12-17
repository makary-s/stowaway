package core

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestTreeExchange(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(filepath.Join(src, "nested", "empty"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "a"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(src, "nested")
	if err := os.Chmod(nested, 0500); err != nil {
		t.Fatal(err)
	}
	first, err := Read(root, "src")
	if err != nil {
		t.Fatal(err)
	}
	if err = Replace(root, "copy", Snapshot{}, first); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(nested, "a"), filepath.Join(nested, "b")); err != nil {
		t.Fatal(err)
	}
	next, err := Read(root, "src")
	if err != nil {
		t.Fatal(err)
	}
	if got := TreeDiff(first, next); got != "~ nested\n- nested/a\n+ nested/b\n" {
		t.Fatalf("tree changes: %q", got)
	}
	if err = Replace(root, "copy", first, next); err != nil {
		t.Fatal(err)
	}
	if err = Replace(root, "copy", first, first); err == nil {
		t.Fatal("replaced a changed tree")
	}
	got, err := Read(root, "copy")
	if err != nil || got.Hash != next.Hash || !got.Tree["nested/empty"].Mode.IsDir() || string(got.Tree["nested/b"].Data) != "original" {
		t.Fatalf("copy: %+v %v", got, err)
	}
}

func TestTreeRejectsUnsafeDescendants(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{".GiT", ".stowaway", ".arc", "link"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(root, name, "nested")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, name)
			var err error
			if name == "link" {
				err = os.Symlink(root, file)
			} else {
				err = os.Mkdir(file, 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = Read(root, name); err == nil {
				t.Fatalf("accepted unsafe %s", file)
			}
		})
	}
}

func TestRetainTreeEditedDuringExchange(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "backup", "entry"), 0700); err != nil {
		t.Fatal(err)
	}
	old, err := Read(root, "backup/entry")
	if err != nil {
		t.Fatal(err)
	}
	if err = Replace(root, "installed", Snapshot{}, old); err != nil {
		t.Fatal(err)
	}
	edit := NewSnapshot([]byte("unique"), 0600)
	if err = Replace(root, "backup/entry/new", Snapshot{}, edit); err != nil {
		t.Fatal(err)
	}
	stage, err := openDir(filepath.Join(root, "backup"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(stage)
	if err = verifyInstall(root, "installed", "backup", stage, old, old); err == nil {
		t.Fatal("missed a new descendant")
	}
	if got, err := Read(root, "backup/entry/new"); err != nil || got.Hash != edit.Hash {
		t.Fatalf("lost edit: %+v %v", got, err)
	}
}

func TestReplaceCheckedPinsWorktreeBeforeProviderCheck(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "mount")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	calls := 0
	check := func() error {
		calls++
		if calls == 1 {
			if err := os.Rename(root, filepath.Join(base, "detached")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			return nil
		}
		return os.ErrNotExist
	}
	if err := ReplaceChecked(root, "meta/id", Snapshot{}, NewSnapshot([]byte("uuid"), 0600), check); err == nil {
		t.Fatal("ignored provider failure")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("wrote to underlying mount: %v %v", entries, err)
	}
	entries, err = os.ReadDir(filepath.Join(base, "detached"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("wrote to detached root: %v %v", entries, err)
	}
}
