package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSyncInheritance(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	p := Project{State: filepath.Join(base, "state")}
	expect := func(mode, source string) {
		t.Helper()
		got, err := Effective(p)
		if err != nil || got != (Setting{Mode: mode, Source: source}) {
			t.Fatalf("expected %s %s, got %+v: %v", source, mode, got, err)
		}
	}
	set := func(mode string, global bool) {
		t.Helper()
		if _, err := Configure(p, mode, global, mode == ""); err != nil {
			t.Fatal(err)
		}
	}
	expect("safe", "default")
	if list, err := os.ReadDir(base); err != nil || len(list) != 0 {
		t.Fatal("reading sync created state")
	}
	set("auto", true)
	expect("auto", "global")
	set("manual", false)
	expect("manual", "local")
	set("", false)
	expect("auto", "global")
	set("safe", true)
	expect("safe", "global")
	set("safe", false)
	set("auto", true)
	expect("safe", "local")
	if _, err := Configure(p, "invalid", false, false); err == nil {
		t.Fatal("accepted invalid mode")
	}
	expect("safe", "local")
	if err := os.WriteFile(filepath.Join(p.State, "sync"), []byte("unknown"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Effective(p); err == nil {
		t.Fatal("invalid override allowed global auto")
	}
}

func TestCacheMoveAndDuplicate(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(base, "cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	id, err := UUID()
	if err != nil {
		t.Fatal(err)
	}
	fixture := func() Project {
		dir := gitFixture(t)
		gitSetup(t, dir, "remote", "add", "origin", "https://example.org/shared")
		p, err := Discover(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = Replace(p.State, "id", Snapshot{}, NewSnapshot([]byte(id), 0600)); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := fixture()
	if got, err := Known(p.ID); err != nil || len(got) != 0 {
		t.Fatalf("empty cache: %v %v", got, err)
	}
	if err = Register(p, id); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(base, "moved")
	if err = os.Rename(p.Root, moved); err != nil {
		t.Fatal(err)
	}
	p, err = Discover(moved, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = Register(p, id); err != nil {
		t.Fatal(err)
	}
	expect := func(ambiguous bool) {
		t.Helper()
		got, err := Known(p.ID)
		if err != nil || len(got) != 1 || got[0].ID != id || got[0].Root != p.Root || (got[0].Problem != "") != ambiguous {
			t.Fatalf("expected moved worktree (ambiguous %v), got %+v: %v", ambiguous, got, err)
		}
	}
	expect(false)
	if err = Register(fixture(), id); err == nil {
		t.Fatal("accepted duplicate")
	}
	expect(true)
	if err = Register(p, id); err == nil {
		t.Fatal("silently resolved duplicate")
	}
	expect(true)
}

func TestKnownIsolatesUnsafeAddress(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root, err := cacheDir("test")
	if err != nil {
		t.Fatal(err)
	}
	good := "00000000-0000-4000-8000-000000000001"
	bad := "00000000-0000-4000-8000-000000000002"
	if err := Replace(root, good, Snapshot{}, NewSnapshot([]byte("/work/tree"), 0600)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(good, filepath.Join(root, bad)); err != nil {
		t.Fatal(err)
	}
	got, err := Known("test")
	if err != nil || len(got) != 2 || got[0] != (Candidate{ID: good, Root: "/work/tree"}) || got[1].Problem == "" || got[1].Root != "" {
		t.Fatalf("unexpected candidates: %+v %v", got, err)
	}
}
