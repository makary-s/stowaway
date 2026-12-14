package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDirectoryEligibility(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s (%v)", args, out, err)
		}
	}
	git("init", "-q")
	git("config", "core.ignoreCase", "true")
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("cache/\nlocal*\n"), 0600); err != nil {
		t.Fatal(err)
	}
	provider := gitProvider(config{}.Ignore)
	repo, matched, err := provider.Resolve(root)
	if err != nil || !matched {
		t.Fatalf("resolve Git: %v", err)
	}
	c := Config{Root: root, provider: provider, fold: repo.IgnoreCase}
	if err := c.LoadRules(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"cache", "unignored"} {
		if err := c.CheckDirectory(path); err == nil {
			t.Errorf("accepted %q without matching ignore rules for both directory and link", path)
		}
	}
	key := "local[1]"
	if err := os.Mkdir(filepath.Join(root, key), 0700); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckDirectory(key); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, key, "tracked"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	git("--literal-pathspecs", "add", "-f", "--", key)
	for _, path := range []string{key, "LOCAL[1]"} {
		if err := c.CheckDirectory(path); err == nil {
			t.Errorf("accepted %q with a tracked child under a literal path", path)
		}
	}
}

func TestPluginDirectoryCheck(t *testing.T) {
	root := t.TempDir()
	dir := t.TempDir()
	c := Config{Root: root, provider: externalProvider(dir, manifest{}, nil), Ignored: func(string) (bool, error) { return true, nil }}
	if err := c.CheckDirectory("settings"); err == nil {
		t.Fatal("plugin with no tracking command allowed directory sharing")
	}
	script := `#!/bin/sh
test -f marker || exit 2
case "$1" in
    'local settings') exit 0 ;;
    tracked) echo tracked/file ;;
    *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "tracked"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "marker"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	c.provider = externalProvider(dir, manifest{Tracked: stringList{"./tracked"}}, nil)
	if err := c.CheckDirectory("local settings"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"tracked", "error"} {
		if err := c.CheckDirectory(path); err == nil {
			t.Errorf("accepted %q without confirming it is untracked", path)
		}
	}
}
