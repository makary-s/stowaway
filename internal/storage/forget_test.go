package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"stowaway/internal/filesystem"
)

func TestInterruptedForget(t *testing.T) {
	for step, name := range []string{"before first redirect", "between redirects", "before directory", "after directory"} {
		t.Run(name, func(t *testing.T) {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			dir := t.TempDir()
			p, err := Open(dir, "", "sample")
			check(err)
			check(os.Mkdir(p.meta, 0700))
			root := p.projectRoot("default")
			const key = "config"
			tree := entryContent(root, key)
			check(os.MkdirAll(tree, 0700))
			var policy filesystem.PathPolicy
			redirects := []string{"config/a", "config/b"}
			for _, k := range redirects {
				target := filepath.Join(tree, filepath.Base(k))
				check(os.WriteFile(target, []byte(k), 0600))
				check(os.MkdirAll(entrySlot(root, k), 0700))
				rel, err := filepath.Rel(entrySlot(root, k), target)
				check(err)
				check(os.Symlink(rel, entryContent(root, k)))
			}
			version, err := policy.TreeVersion(tree, false)
			check(err)
			check(writeForgotten(root, map[string]string{key: "directory", redirects[0]: "file", redirects[1]: "file"}))
			check(p.saveJSON(forgetName, forgetJournal{"sample", "default", key, version, redirects}))
			for i, k := range []string{redirects[0], redirects[1], key} {
				if i < step {
					check(os.Rename(entrySlot(root, k), filepath.Join(p.meta, filepath.Base(k))))
				}
			}
			p, err = Open(dir, "", "sample")
			check(err)
			if !p.UnionPending() || p.CheckProjectUnion() == nil {
				t.Fatal("unreported interrupted forget")
			}
			if step < 3 {
				edit := filepath.Join(tree, "unapproved")
				check(os.WriteFile(edit, nil, 0600))
				if p.ResumeUnion("", policy, nil) == nil {
					t.Fatal("accepted changed tree")
				}
				check(os.Remove(edit))
				for _, k := range redirects[step:] {
					if _, err := os.Readlink(entryContent(root, k)); err != nil {
						t.Fatal("removed a redirect before checking the tree")
					}
				}
			}
			check(p.ResumeUnion("", policy, nil))
			check(p.Reload())
			inv, err := p.Inventory("default")
			check(err)
			if p.UnionPending() || len(inv.Keys) != 0 || len(inv.Recorded) != 3 {
				t.Fatalf("incorrect replay: %+v", inv)
			}
			for _, k := range []string{key, redirects[0], redirects[1]} {
				if err := os.WriteFile(entryContent(root, k), nil, 0600); !os.IsNotExist(err) {
					t.Fatalf("public slot survived for %s: %v", k, err)
				}
			}
		})
	}
}

func TestPublicationAndHistory(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	p, err := Open(t.TempDir(), "", "project")
	check(err)
	root := p.projectRoot("default")
	const key = "app/config"
	path, err := p.SnapshotPath("default", key, true)
	check(err)
	check(writeForgotten(root, map[string]string{key: "directory"}))
	build := func(dest string) error {
		if err := os.WriteFile(path, nil, 0600); !os.IsNotExist(err) {
			t.Fatal("public slot visible during staging")
		}
		return os.WriteFile(dest, []byte("original"), 0600)
	}
	failed := errors.New("connection failed")
	if err := p.PublishEntry("default", key, "", build, func() error { return failed }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if kind, err := p.ForgottenKind("default", key); err != nil || kind != "directory" {
		t.Fatalf("lost history: %q, %v", kind, err)
	}
	check(p.PublishEntry("default", key, "", build, func() error {
		// Just after publication the old history still exists.
		owner, _, tree, err := p.LinkTarget(path, key)
		if err != nil || owner != "default" || tree {
			t.Fatalf("live file lost priority: %q, %v", owner, err)
		}
		return nil
	}))
	if kind, err := p.ForgottenKind("default", key); err != nil || kind != "" {
		t.Fatalf("stale history: %q, %v", kind, err)
	}
	info, err := os.Lstat(path)
	check(err)
	kept := filepath.Join(t.TempDir(), "kept")
	check(os.WriteFile(kept, []byte("other"), 0600))
	if p.ForgetFile("default", key, path, info, kept) == nil {
		t.Fatal("accepted changed local version")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatal("lost original on rollback")
	}
	history := filepath.Join(root, "forgotten.json")
	for _, bad := range []string{`{`, `{"version":1,"entries":{"../x":"file"}}`, `{"version":1,"entries":{"x":"invalid"}}`, `{"version":1,"entries":null}`} {
		check(os.WriteFile(history, []byte(bad), 0600))
		if p.CheckHistory() == nil || p.ForgetFile("default", key, path, info, "") == nil {
			t.Fatal("accepted corrupt history")
		}
		inv, err := p.Inventory("default")
		check(err)
		if len(inv.Keys) != 1 || inv.Keys[0] != key {
			t.Fatal("history hid live version")
		}
	}
}

func TestStorageBoundaries(t *testing.T) {
	p, err := Open(t.TempDir(), "", "project")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a/.stowaway/b", "a/.Git/config", strings.Repeat("a/", unix.PathMax/2) + "b"} {
		if _, err := p.SnapshotPath("default", key, true); err == nil {
			t.Fatalf("accepted %q", key)
		}
	}
	root := p.projectRoot("default")
	if err := os.MkdirAll(filepath.Join(root, "unexpected"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Inventory("default"); err == nil {
		t.Fatal("unknown project data appeared empty")
	}
}
