package core

import (
	"os"
	"path/filepath"
	"testing"
)

func gitFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := t.TempDir()
	gitSetup(t, root, "init", "-q")
	return root
}

func gitSetup(t *testing.T, root string, args ...string) {
	t.Helper()
	if _, err := runGit(root, args...); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
}

func TestGitProjectIdentity(t *testing.T) {
	root := gitFixture(t)
	gitSetup(t, root, "-c", "user.name=test", "-c", "user.email=test@example.org", "commit", "-qm", "fixture", "--allow-empty")
	linked := filepath.Join(t.TempDir(), "linked")
	gitSetup(t, root, "worktree", "add", "--detach", linked)
	read := func(dir string, write bool) Project {
		t.Helper()
		p, err := Discover(dir, write)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	preview := read(root, false)
	if _, err := os.Stat(preview.State); !os.IsNotExist(err) {
		t.Fatalf("unexpected state: %v", err)
	}
	if _, err := runGit(root, "config", "--local", "--get", "stowaway.v2id"); !gitNoMatch(err) {
		t.Fatalf("unexpected ID: %v", err)
	}
	main := read(root, true)
	other := read(linked, false)
	if main.ID == "" || main.ID != other.ID || main.State == other.State {
		t.Fatalf("worktrees: %+v %+v", main, other)
	}
	clone := gitFixture(t)
	if read(clone, true).ID == main.ID {
		t.Fatal("unrelated local projects share identity")
	}
	gitSetup(t, root, "remote", "add", "origin", "git@EXAMPLE.org:team/project.git")
	gitSetup(t, clone, "remote", "add", "origin", "https://example.org/team/project")
	if read(linked, false).ID != read(clone, false).ID {
		t.Fatal("same origin should share identity")
	}
}

func TestGitSubtreeProtection(t *testing.T) {
	root := gitFixture(t)
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.env\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "tracked.env"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	gitSetup(t, root, "add", "-f", "sub/tracked.env")
	if err := os.Symlink(t.TempDir(), filepath.Join(sub, "escape")); err != nil {
		t.Fatal(err)
	}
	p, err := Discover(sub, false)
	if err != nil {
		t.Fatal(err)
	}
	key, err := p.Key("./local.env")
	if err != nil || key != "sub/local.env" {
		t.Fatalf("scoped key %q: %v", key, err)
	}
	if err := p.Check(key, false); err != nil {
		t.Fatal(err)
	}
	if p.Check("sub/private", false) == nil || p.Check("sub/private", true) != nil {
		t.Fatal("force should override ignore")
	}
	for _, key := range []string{"outside.env", "sub/../outside.env", "sub/.GIT/config", "sub/.stowaway/state.json", "sub/tracked.env", "sub/escape", "sub/escape/file.env"} {
		if err := p.Check(key, true); err == nil {
			t.Errorf("force accepted %q", key)
		}
	}
}

func TestGitDirectoryProtection(t *testing.T) {
	root := gitFixture(t)
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("private/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Discover(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.CheckDir("private", false); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(root, "private"), 0700); err != nil {
		t.Fatal(err)
	}
	tracked := filepath.Join(root, "private", "child")
	if err = os.WriteFile(tracked, nil, 0600); err != nil {
		t.Fatal(err)
	}
	gitSetup(t, root, "add", "-f", "private/child")
	if err = os.Remove(tracked); err != nil {
		t.Fatal(err)
	}
	if p.CheckDir("private", true) == nil {
		t.Fatal("tracked descendant missing from disk was ignored")
	}
}

func TestGitLinkProtection(t *testing.T) {
	root := gitFixture(t)
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.env\nprivate/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "private"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop.env", filepath.Join(root, "loop.env")); err != nil {
		t.Fatal(err)
	}
	p, err := Discover(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.CheckLink("loop.env", false); err != nil {
		t.Fatal(err)
	}
	if p.Check("loop.env", true) == nil || p.CheckLink("loop.env/child", true) == nil {
		t.Fatal("symlinks are only safe at the selected link leaf")
	}
	if p.CheckLink("private", false) == nil {
		t.Fatal("directory-only ignore rule would expose a symlink")
	}
	gitSetup(t, root, "add", "-f", "loop.env")
	if p.CheckLink("loop.env", true) == nil {
		t.Fatal("force accepted a tracked link")
	}
}
