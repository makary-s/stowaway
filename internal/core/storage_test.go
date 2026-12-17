package core

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestReplaceChecksPermissionsAndContents(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private")
	key := "files/.env"
	missing, err := Read(root, key)
	if err != nil || missing.Hash != "" {
		t.Fatalf("missing file: %+v, %v", missing, err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("read created %s", root)
	}
	unlock, err := Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	original := NewSnapshot([]byte("original"), 0600)
	if err := Replace(root, key, missing, original); err != nil {
		t.Fatal(err)
	}
	next := NewSnapshot([]byte("next"), 0750)
	for _, stale := range []Snapshot{missing, NewSnapshot(original.Data, 0644), NewSnapshot(next.Data, 0600)} {
		if err := Replace(root, key, stale, next); err == nil {
			t.Fatal("overwrote unexpected file")
		}
	}
	if err := Replace(root, key, original, next); err != nil {
		t.Fatal(err)
	}
	got, err := Read(root, key)
	if err != nil || string(got.Data) != "next" || got.Mode != 0750 {
		t.Fatalf("after replacement: %+v, %v", got, err)
	}
	for _, dir := range []string{root, filepath.Join(root, "files")} {
		info, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0700 {
			t.Fatalf("private directory %s: %v, %v", dir, info, err)
		}
	}
}

func TestRefuseRedirectedPaths(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"link", "link/.env", "../escape", ".", outside} {
		if _, err := Read(root, key); err == nil {
			t.Errorf("accepted read of %s", key)
		}
		if err := Replace(root, key, Snapshot{}, NewSnapshot([]byte("data"), 0600)); err == nil {
			t.Errorf("accepted write of %s", key)
		}
	}
}

func TestPreserveUnexpectedDisplacedVersion(t *testing.T) {
	root := t.TempDir()
	old := NewSnapshot([]byte("base"), 0600)
	edited := NewSnapshot([]byte("concurrent edit"), 0600)
	next := NewSnapshot([]byte("new"), 0600)
	if err := Replace(root, ".env", Snapshot{}, next); err != nil {
		t.Fatal(err)
	}
	if err := Replace(root, "backup/entry", Snapshot{}, edited); err != nil {
		t.Fatal(err)
	}
	stage, err := openDir(filepath.Join(root, "backup"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(stage)
	if err := verifyInstall(root, ".env", "backup", stage, old, next); err == nil {
		t.Fatal("missed concurrent edit")
	}
	for key, want := range map[string]Snapshot{".env": next, "backup/entry": edited} {
		got, err := Read(root, key)
		if err != nil || got.Hash != want.Hash {
			t.Fatalf("lost %s: %v", key, err)
		}
	}
}

func TestExchangeLinkWithFileOrDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	tree, err := Read(root, "empty")
	if err != nil {
		t.Fatal(err)
	}
	link := LinkSnapshot("../missing")
	for _, copy := range []Snapshot{NewSnapshot([]byte("private"), 0600), tree} {
		if err := Replace(root, "local", Snapshot{}, copy); err != nil {
			t.Fatal(err)
		}
		if err := Replace(root, "local", copy, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(root, "local"); err == nil {
			t.Fatal("ordinary reads must reject dangling links")
		}
		got, err := ReadEntry(root, "local")
		if err != nil || got.Link != link.Link || got.Hash != link.Hash {
			t.Fatalf("link %v: %v", got, err)
		}
		if err := Replace(root, "local", link, copy); err != nil {
			t.Fatal(err)
		}
		if err := RemoveChecked(root, "local", copy, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRemoveCheckedPreservesRetargetedLink(t *testing.T) {
	root := t.TempDir()
	file := NewSnapshot([]byte("keep"), 0600)
	if err := Replace(root, "target", Snapshot{}, file); err != nil {
		t.Fatal(err)
	}
	old, next := LinkSnapshot("old"), LinkSnapshot("target")
	if err := Replace(root, "local", Snapshot{}, old); err != nil {
		t.Fatal(err)
	}
	calls := 0
	check := func() error {
		calls++
		if calls == 2 {
			return Replace(root, "local", old, next)
		}
		return nil
	}
	if err := RemoveChecked(root, "local", old, check); err == nil {
		t.Fatal("removed a retargeted link")
	}
	if got, err := ReadEntry(root, "local"); err != nil || got.Hash != next.Hash {
		t.Fatalf("changed link %v: %v", got, err)
	}
	if err := RemoveChecked(root, "local", next, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(root, "target"); err != nil || got.Hash != file.Hash {
		t.Fatalf("changed target %v: %v", got, err)
	}
}
