package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPreserveReviewedLink(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(err)
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(base, key))
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	old := filepath.Join(os.Getenv("XDG_DATA_HOME"), "stowaway")
	repo, backup := filepath.Join(base, "repo"), filepath.Join(base, "backup")
	write := func(path, value string) {
		t.Helper()
		must(os.MkdirAll(filepath.Dir(path), 0700))
		must(os.WriteFile(path, []byte(value), 0600))
	}
	git := func(args ...string) { t.Helper(); must(exec.Command("git", args...).Run()) }
	git("init", "-q", repo)
	const uuid = "e6edbccf-484d-401c-a7cf-6052d69f211e"
	git("-C", repo, "config", "stowaway.id", uuid)
	origin := filepath.Join(base, "origin")
	must(os.Mkdir(origin, 0700))
	git("-C", repo, "remote", "add", "origin", origin)
	write(filepath.Join(repo, ".gitignore"), ".env\nother.local\n")
	write(filepath.Join(old, ".stowaway/writer.lock"), "")
	write(filepath.Join(old, ".stowaway/projects.json"), fmt.Sprintf(`{"version":1,"repositories":{"%s":"legacy"},"aliases":{},"origins":{"git%%2Flocal%%2F%x":"legacy"}}`, uuid, sha256.Sum256([]byte(origin))))
	slot := func(key string) string { return filepath.Join(old, "default/legacy/shared", key, ".stowaway", key) }
	write(slot(".env"), "shared")
	write(slot("other.local"), "ordinary")
	private, external := filepath.Join(repo, ".env"), filepath.Join(base, "private settings")
	write(external, "private")
	must(os.Symlink(external, private))
	other := filepath.Join(repo, "other.local")
	must(os.Symlink(slot("other.local"), other))
	before, e := os.Lstat(private)
	must(e)
	for _, args := range [][]string{{repo}, {"--keep-link", private, external + "wrong", repo}, {"--keep-link", other, slot("other.local"), repo}, {"--keep-link", private, external, "--keep-link", other, external, repo}} {
		if run(append([]string{"scan", "legacy", backup}, args...)) == nil {
			t.Fatal("accepted invalid exception")
		}
	}
	for _, action := range []string{"scan", "prepare", "apply", "rollback"} {
		must(run([]string{action, "legacy", backup, "--keep-link", private, external, repo}))
		after, e := os.Lstat(private)
		must(e)
		dest, e := os.Readlink(private)
		must(e)
		data, e := os.ReadFile(external)
		must(e)
		if !os.SameFile(before, after) || dest != external || string(data) != "private" {
			t.Fatal("private link or data changed")
		}
		if _, e = os.Lstat(filepath.Join(repo, ".git/stowaway/v2/files/.env")); !os.IsNotExist(e) {
			t.Fatal("bound a private link")
		}
		current, e := os.Readlink(other)
		must(e)
		if (action == "apply") == (current == slot("other.local")) {
			t.Fatal("unexpected state of managed sibling")
		}
	}
}
