package selection

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestIgnoreScopes(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		".localignore":     "\ufeffbom\r\n*.env\nblocked/\nsub/**/foo\nraw/**\n!raw/keep\n*.{a,b}\nreadme  \nspace\\ \nabc**xyz\n",
		"sub/.localignore": "!allow.env\n/only\n\\!special\n",
		"sub/custom":       "allow.env\n",
	}
	for k, v := range files {
		if err := os.WriteFile(filepath.Join(root, k), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check, err := New(root, []string{".localignore", "custom"}, nil, nil, IgnoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{
		"bom": true, "sub/only": true, "sub/deep/only": false, "sub/x/foo": true, "sub/foo": true,
		"blocked/any": true, "sub/allow.env": true, "sub/!special": true, "a.env": true, "a.ENV": false,
		"raw": false, "raw/keep": false, "raw/sub/any": true, "file.a": false, "file.{a,b}": true,
		"readme": true, "space ": true, "space": false, "abc1xyz": true,
	} {
		if got, err := check.Ignored(key); err != nil || got != want {
			t.Errorf("%q: got %v, %v, want %v", key, got, err, want)
		}
	}
}

func TestGlobSelection(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "src")
	if err := os.MkdirAll(filepath.Join(cwd, "dir"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.local", "b.local", ".local", "dir/.local", "[a].local"} {
		if err := os.WriteFile(filepath.Join(cwd, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("dir", filepath.Join(cwd, "alias")); err != nil {
		t.Fatal(err)
	}
	selector := Selector{Root: root, Scope: "src"}
	matches, problems := selector.Expand(nil, []string{"**/.local", "[!a].local", "b.local", "[a].local", "missing/*.local", "alias/*.local", "../*.local"}, false, false)
	var keys []string
	for _, match := range matches {
		keys = append(keys, match.Path)
	}
	want := []string{"src/.local", "src/[a].local", "src/b.local", "src/dir/.local"}
	if !slices.Equal(keys, want) || len(problems) != 3 {
		t.Fatalf("keys %v problems %v", keys, problems)
	}
}
