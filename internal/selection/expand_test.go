package selection

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func selectionTree(t testing.TB, paths ...string) Selector {
	t.Helper()
	s := Selector{Root: t.TempDir(), Scope: "app", Known: map[string]Kind{}}
	for _, name := range paths {
		key := filepath.Join(s.Scope, name)
		for parent := filepath.Dir(key); parent != s.Scope; parent = filepath.Dir(parent) {
			s.Known[parent] = Directory
		}
		s.Known[key] = File
		if err := os.MkdirAll(filepath.Join(s.Root, filepath.Dir(key)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.Root, key), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestSelection(t *testing.T) {
	s := selectionTree(t, "a.local", "cfgAx.local", "cfg/x.local", ".env", "cfg/.env", ".hidden/x.local", ".hidden/.env")
	s.Known["app2/outside.local"] = File
	s.Known["app/stored.local"] = File
	for _, test := range []struct {
		arg    string
		shared bool
		want   []Candidate
	}{
		{"cfg[!0]x.local", true, []Candidate{{"app/cfgAx.local", File}}},
		{"**/.env", true, []Candidate{{"app/.env", File}, {"app/cfg/.env", File}}},
		{"**/.hidden/**", true, []Candidate{{"app/.hidden/x.local", File}}},
		{"cfg/**", true, []Candidate{{"app/cfg/x.local", File}}},
		{"**/**/**/", true, []Candidate{{"app/cfg", Directory}}},
		{"*/", false, []Candidate{{"app/cfg", Directory}}},
		{"**", false, []Candidate{{"app/a.local", File}, {"app/cfg/x.local", File}, {"app/cfgAx.local", File}}},
		{"*.local", true, []Candidate{{"app/a.local", File}, {"app/cfgAx.local", File}, {"app/stored.local", File}}},
		{filepath.Join(s.Root, "app", "cfg", "*.local"), true, []Candidate{{"app/cfg/x.local", File}}},
	} {
		t.Run(test.arg, func(t *testing.T) {
			got, problems := s.Expand(nil, []string{test.arg, test.arg}, false, test.shared)
			if len(problems) > 0 || !slices.Equal(got, test.want) {
				t.Fatalf("got %v, %v, want %v", got, problems, test.want)
			}
		})
	}
	for _, arg := range []string{"../*.local", "cfg/../*.local", "*/../a.local", "Cfg/**", "absent/*", "cfg/**/", "no*/[bad", "x\x00"} {
		got, problems := s.Expand(nil, []string{arg}, false, true)
		if len(got) > 0 || len(problems) != 1 || errors.Is(problems[0].Err, path.ErrBadPattern) != (arg == "no*/[bad") {
			t.Errorf("%q: got %v, %v", arg, got, problems)
		}
	}
}

func TestExactBeforeGlob(t *testing.T) {
	s := selectionTree(t, "[a]", "a", "cfg1/item")
	delete(s.Known, "app/[a]")
	s.Known["app/cfg[1]"] = Directory
	s.Known["app/[bad"] = File
	args := []string{"[a]", "[bad", "cfg[1]/", "cfg[1]"}
	want := []Candidate{{"app/[a]", Any}, {"app/[bad", Any}, {"app/cfg[1]", Directory}}
	for _, shared := range []bool{false, true} {
		got, problems := s.Expand(nil, args, false, shared)
		if len(problems) > 0 || !slices.Equal(got, want) {
			t.Errorf("shared=%t: got %v, %v", shared, got, problems)
		}
	}
	keys, exact, err := s.Inspect(args, false)
	if err != nil || len(keys) != len(want) || !exact["app/[a]"] || !exact["app/[bad"] || !exact["app/cfg[1]"] {
		t.Errorf("inspection: %v, %v, %v", keys, exact, err)
	}
	got, problems := s.Expand(nil, []string{"*.local"}, true, true)
	if len(problems) != 0 || !slices.Equal(got, []Candidate{{"app/*.local", Any}}) {
		t.Errorf("literal: %v, %v", got, problems)
	}
}

func TestInspectionScope(t *testing.T) {
	s := selectionTree(t, "a", "cfg/x.local", "cfgAx.local")
	delete(s.Known, "app/cfg")
	s.Known["app2/private"] = File
	for _, args := range [][]string{nil, {"."}} {
		keys, _, err := s.Inspect(args, false)
		if err != nil || !slices.Equal(keys, []string{"app/a", "app/cfg/x.local", "app/cfgAx.local"}) {
			t.Errorf("%v: got %v, %v", args, keys, err)
		}
	}
	keys, exact, err := s.Inspect([]string{"cfg/", "unknown"}, false)
	if err != nil || !slices.Equal(keys, []string{"app/cfg/x.local", "app/unknown"}) || !exact["app/unknown"] {
		t.Errorf("directory and missing file: %v, %v, %v", keys, exact, err)
	}
	keys, exact, err = s.Inspect([]string{"cfg/"}, true)
	if err != nil || !slices.Equal(keys, []string{"app/cfg"}) || !exact["app/cfg"] {
		t.Errorf("literal directory: %v, %v, %v", keys, exact, err)
	}
}

func TestIncompatibleKinds(t *testing.T) {
	s := selectionTree(t, "config")
	s.Known["app/config"] = Directory
	got, problems := s.Expand(nil, []string{"conf*", "conf*/"}, false, true)
	if len(got) != 0 || len(problems) != 1 {
		t.Fatalf("got %v, %v", got, problems)
	}
}

func TestConfiguredScope(t *testing.T) {
	s := selectionTree(t, "*.local", "a.local", "cache/named.local", "cache/private.local", "sub/child.local")
	if err := os.Symlink("sub", filepath.Join(s.Root, s.Scope, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Root, "other.local"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	ignored := func(key string) (bool, error) { return key == "app/cache/", nil }
	got, err := Configured(nil, s.Root, s.Scope, []string{"app/", "app/*.local", "**/*.local", "app/cache/named.local"}, ignored)
	want := []Candidate{{"app/*.local", File}, {"app/a.local", File}, {"app/cache/named.local", File}, {"app/sub/child.local", File}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
}

func FuzzSelection(f *testing.F) {
	local := selectionTree(f, "a", "x.local", "cfgAx.local", "cfg/x.local", "cfg/cfg/b", ".env", "cfg/.env", ".hidden/x.local", "cfg/.hidden/.env")
	stored := Selector{Root: f.TempDir(), Scope: local.Scope, Known: local.Known}
	local.Known = nil
	if err := os.Mkdir(filepath.Join(stored.Root, stored.Scope), 0700); err != nil {
		f.Fatal(err)
	}
	for _, seed := range []string{"**", "*/", "cfg/**", "**/.env", "**/**/cfg/**", "**/.hidden/*", "cfg[!0]x.local", "[bad", "??*/?.local"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, arg string) {
		if len(arg) > 80 || !HasGlob(arg) || strings.ContainsAny(arg, "{}\x00") || !filepath.IsLocal(arg) || filepath.Clean(arg) != strings.TrimSuffix(arg, "/") {
			t.Skip()
		}
		args := []string{arg, arg}
		left, lerr := local.Expand(nil, args, false, false)
		right, rerr := stored.Expand(nil, args, false, true)
		if !slices.Equal(left, right) || len(lerr) != len(rerr) {
			t.Fatalf("%q: local %v %v, stored %v %v", arg, left, lerr, right, rerr)
		}
		for i, match := range left {
			if !strings.HasPrefix(match.Path, "app/") || i > 0 && left[i-1].Path >= match.Path {
				t.Fatalf("%q: expected unique ordered paths within scope, got %v", arg, left)
			}
		}
	})
}
