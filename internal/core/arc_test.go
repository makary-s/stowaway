package core

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestArcMountProtection(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	config := filepath.Join(home, "config")
	plugins := filepath.Join(config, "stowaway-v2/plugins")
	if err := os.MkdirAll(plugins, 0700); err != nil {
		t.Fatal(err)
	}
	source, err := filepath.Abs("../../integrations/arc")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(source, filepath.Join(plugins, "arc")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))
	t.Setenv("MOCK_ROOT", root)
	t.Setenv("MOCK_MOUNT", "first")
	t.Setenv("MOCK_TRACKED", "")
	if err = os.WriteFile(filepath.Join(home, "arc"), []byte(`#!/bin/sh
case "$*" in
 root) [ -n "$MOCK_MOUNT" ] || { echo "Not a mounted arc repository." >&2; exit 1; }; echo "$MOCK_ROOT" ;;
 "info --json --mount") printf '{"repository":"arcadia","repository_type":"vfs","mount_id":"%s"}\n' "$MOCK_MOUNT" ;;
 "ls-files --cached -- "*) if [ "$4" = "$MOCK_TRACKED" ];then echo "$4/child";fi ;;
 "status --json --ignored -u all -- .") echo "$MOCK_STATUS" ;;
 *) exit 2 ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	ignore := filepath.Join(root, ".arcignore")
	if err = os.WriteFile(ignore, []byte(".cache\n*.env\n!public.env\nprivate/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Discover(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if p.MountID != "first" || p.State != filepath.Join(p.Root, arcState) {
		t.Fatalf("bad Arc identity: %+v", p)
	}
	t.Setenv("MOCK_STATUS", `{"status":{"ignored":[{"path":"private/.env"},{"path":"private/skip/.env"},{"path":"external/file"},{"path":".cache/stowaway/v2/id"}],"untracked":[{"path":"public.env"}]}}`)
	if err = os.MkdirAll(filepath.Join(root, "private/skip"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(home, filepath.Join(root, "external")); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"private/.env", "public.env", "tracked"} {
		if err = os.WriteFile(filepath.Join(root, key), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	err = p.walkArc(p.Root, func(path string, d fs.DirEntry, err error) error {
		got = append(got, d.Name())
		if d.Name() == "skip" {
			return fs.SkipDir
		}
		return err
	})
	if err != nil || !slices.Equal(got, []string{"external", "private", ".env", "skip", "public.env"}) {
		t.Fatalf("walk: %v %v", got, err)
	}
	if err = p.Check("local.env", false); err != nil {
		t.Fatal(err)
	}
	if err = p.CheckDir("private", false); err != nil {
		t.Fatal(err)
	}
	if p.Check("public.env", false) == nil {
		t.Fatal("negated pattern accepted")
	}
	for _, key := range []string{".arc/HEAD", ".cache", ".cache/stowaway", arcState + "/id"} {
		if p.Check(key, true) == nil {
			t.Fatalf("accepted %q", key)
		}
	}
	t.Setenv("MOCK_TRACKED", "private")
	if p.CheckDir("private", true) == nil {
		t.Fatal("tracked descendant accepted")
	}
	t.Setenv("MOCK_TRACKED", arcState)
	if p.Revalidate() == nil {
		t.Fatal("tracked state accepted")
	}
	t.Setenv("MOCK_TRACKED", "")
	for _, mount := range []string{"second", ""} {
		t.Setenv("MOCK_MOUNT", mount)
		if p.Revalidate() == nil {
			t.Fatal("mount discontinuity accepted")
		}
	}
	if _, err = os.Stat(filepath.Join(root, ".cache")); !os.IsNotExist(err) {
		t.Fatalf("created state: %v", err)
	}
	t.Setenv("MOCK_MOUNT", "first")
	if err = os.WriteFile(ignore, []byte("*.env\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if p.Revalidate() == nil {
		t.Fatal("unignored state accepted")
	}
	if err = os.WriteFile(ignore, []byte(".cache\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(home, filepath.Join(root, ".cache")); err != nil {
		t.Fatal(err)
	}
	if p.Revalidate() == nil {
		t.Fatal("external state accepted")
	}

	if err = os.Remove(filepath.Join(root, ".cache")); err != nil {
		t.Fatal(err)
	}
	id, err := UUID()
	if err != nil {
		t.Fatal(err)
	}
	if err = ReplaceChecked(p.Root, arcState+"/id", Snapshot{}, NewSnapshot([]byte(id), 0600), p.Revalidate); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(p.State, "foreign"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if p.Revalidate() == nil {
		t.Fatal("foreign state accepted")
	}
}
