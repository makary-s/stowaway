package worktree

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"stowaway/internal/project"
	"stowaway/internal/storage"
)

func TestDirectoryLifecycle(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "work")
	store := filepath.Join(base, "store")
	const key = "app/settings"
	const projectID = "example"
	catalog, err := storage.Open(store, "app", projectID)
	if err != nil {
		t.Fatal(err)
	}
	tree := Tree{Config: &project.Config{Root: root, Scope: "app", Directory: store, Project: projectID}, Storage: catalog}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	preview, err := catalog.DirectoryPath("default", key, false)
	check(err)
	if _, err := os.Lstat(store); !os.IsNotExist(err) {
		t.Fatal("preview created storage")
	}
	target, err := catalog.DirectoryPath("default", key, true)
	check(err)
	if preview != target || target != filepath.Join(store, "default", projectID, key) {
		t.Fatal("preview path differs from published path")
	}
	check(catalog.PublishDirectory("default", key, func() error { return os.Mkdir(target, 0700) }))
	check(os.MkdirAll(filepath.Dir(filepath.Join(root, key)), 0700))
	check(os.Symlink(target, filepath.Join(root, key)))
	check(catalog.Rename("default", "primary"))
	owner, err := tree.LinkedStore(key)
	check(err)
	if owner != "primary" {
		t.Fatal("renaming a store broke an existing directory link")
	}
	keys, err := catalog.Keys(owner)
	check(err)
	if !slices.Equal(keys, []string{key}) {
		t.Fatalf("empty directory missing from inventory: %v", keys)
	}
	check(os.WriteFile(filepath.Join(target, "file"), []byte("settings"), 0600))
	check(catalog.Create("clone", owner))
	clone, err := catalog.SnapshotPath("clone", key, false)
	check(err)
	check(os.WriteFile(filepath.Join(clone, "file"), []byte("edit"), 0600))
	data, err := os.ReadFile(filepath.Join(target, "file"))
	check(err)
	if string(data) != "settings" {
		t.Fatal("clone changed original")
	}
	if _, err := catalog.SnapshotPath(owner, key+"/nested", true); err == nil {
		t.Fatal("allowed a file under a shared directory")
	}
	if _, err := catalog.DirectoryPath("clone", "app", true); err == nil {
		t.Fatal("allowed a directory over an existing directory")
	}
	check(os.RemoveAll(target))
	broken, err := tree.BrokenLinks()
	check(err)
	if broken[key] != owner {
		t.Fatalf("forgotten directory link not found: %v", broken)
	}
	check(os.Mkdir(target, 0700))
	owner, err = tree.LinkedStore(key)
	check(err)
	if owner != "primary" {
		t.Fatal("recreated directory did not reconnect")
	}
	check(os.Rename(filepath.Dir(target), filepath.Dir(target)+"-missing"))
	if owner, err := tree.BrokenStore(key); err == nil || owner != "" {
		t.Fatal("allowed pruning a link with an unavailable record")
	}
	check(os.Symlink(filepath.Dir(target)+"-missing", filepath.Dir(target)))
	if _, err := catalog.DirectoryPath("primary", key, true); err == nil {
		t.Fatal("allowed creation through a redirected slot")
	}
	if _, err := catalog.SnapshotPath("primary", key, false); err == nil {
		t.Fatal("allowed reading through a redirected slot")
	}
}

func TestDirectoryCannotHideSharedFile(t *testing.T) {
	catalog, err := storage.Open(t.TempDir(), "", "example")
	if err != nil {
		t.Fatal(err)
	}
	file, err := catalog.SnapshotPath("default", "app/settings", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.DirectoryPath("default", "app", false); err == nil {
		t.Fatal("allowed a directory over an existing file")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.DirectoryPath("default", "app", false); err != nil {
		t.Fatalf("forgotten file still blocks a directory: %v", err)
	}
}
