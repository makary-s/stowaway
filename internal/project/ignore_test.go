package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

func writeIgnore(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func aliasIgnoreDir(t *testing.T, root, target string) {
	t.Helper()
	sub := filepath.Join(target, "sub")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sub, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
}

func checkIgnore(t *testing.T, c *Config, paths map[string]bool) {
	t.Helper()
	if err := c.LoadRules(); err != nil {
		t.Fatal(err)
	}
	for path, want := range paths {
		if got, err := c.Ignored(path); err != nil || got != want {
			t.Errorf("%s: got %v, %v, want %v", path, got, err, want)
		}
	}
}

func TestGitIgnoreSources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s (%v)", args, out, err)
		}
	}
	git("init", "-q")
	git("-c", "user.email=test@example.invalid", "-c", "user.name=Test", "commit", "-qm", "base", "--allow-empty")
	linked := filepath.Join(t.TempDir(), "linked")
	git("worktree", "add", "-q", "--detach", linked)
	writeIgnore(t, filepath.Join(home, "xdg/git/ignore"), "*.private\n")
	writeIgnore(t, filepath.Join(root, ".git/info/exclude"), "!visible.private\n*.repo\n")
	writeIgnore(t, filepath.Join(linked, ".gitignore"), "!visible.repo\n")
	c := Config{Root: linked, provider: gitProvider(yaml.Node{})}
	checkIgnore(t, &c, map[string]bool{
		"sub/config.private": true, "visible.private": false, "local.repo": true, "visible.repo": false,
	})

	git("config", "core.excludesFile", "~/custom ignore")
	writeIgnore(t, filepath.Join(home, "custom ignore"), "/personal\n")
	checkIgnore(t, &c, map[string]bool{"personal": true, "sub/personal": false, "config.private": false, "local.repo": true})

	writeIgnore(t, filepath.Join(linked, "exclusions"), "wrong\n")
	writeIgnore(t, filepath.Join(home, "actual/exclusions"), "right\n")
	aliasIgnoreDir(t, linked, filepath.Join(home, "actual"))
	git("config", "core.excludesFile", "alias/../exclusions")
	checkIgnore(t, &c, map[string]bool{"right": true, "wrong": false})

	cfg, err := parseConfig([]byte("ignore: {files: [.custom]}"))
	if err != nil {
		t.Fatal(err)
	}
	writeIgnore(t, filepath.Join(linked, ".custom"), "explicit\n")
	c.provider = gitProvider(cfg.Ignore)
	checkIgnore(t, &c, map[string]bool{"right": false, "local.repo": false, "explicit": true})
}

func TestPluginGlobalIgnore(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	writeIgnore(t, filepath.Join(home, "actual/.global"), ".agli/\n*.local\nblocked/\n/service/key\n")
	aliasIgnoreDir(t, home, filepath.Join(home, "actual"))
	writeIgnore(t, filepath.Join(home, "override"), "!visible.local\n")
	writeIgnore(t, filepath.Join(root, ".ignore"), "!root.local\n")
	writeIgnore(t, filepath.Join(root, "service/.ignore"), "!sub.local\n")
	writeIgnore(t, filepath.Join(root, "blocked/.ignore"), "!file\n")
	var m manifest
	if err := yaml.Unmarshal([]byte("ignore:\n  files: [.ignore]\n  globalFiles: [~/.missing, ~/alias/../.global, '"+filepath.Join(home, "override")+"']"), &m); err != nil {
		t.Fatal(err)
	}
	c := Config{Root: root, provider: externalProvider("", m, nil)}
	checkIgnore(t, &c, map[string]bool{
		"service/.agli/": true, "service/.agli": false, "blocked/file": true,
		"service/key": true, "other/service/key": false, "other/file.local": true,
		"visible.local": false, "service/root.local": false, "service/sub.local": false,
	})
	writeIgnore(t, filepath.Join(home, "actual/.global"), "[broken\n")
	if err := c.LoadRules(); err == nil {
		t.Fatal("accepted a malformed global ignore file")
	}
}

func TestInvalidGlobalIgnore(t *testing.T) {
	for _, rules := range []string{
		"globalFiles: [~/rules]",
		"globalFiles: [~/rules], command: [echo]",
		"globalFiles: [relative], files: [.ignore]",
	} {
		var m manifest
		if err := yaml.Unmarshal([]byte("ignore: {"+rules+"}"), &m); err != nil {
			t.Fatal(err)
		}
		if _, err := decodeRules(m.Ignore); err == nil {
			t.Errorf("accepted %s", rules)
		}
	}
}
