package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStaleDelivery(t *testing.T) {
	base := t.TempDir()
	for _, v := range []string{"XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(v, filepath.Join(base, v))
	}
	a, b := gitFixture(t), gitFixture(t)
	for _, p := range []string{a, b} {
		gitSetup(t, p, "remote", "add", "origin", "https://example.org/delivery")
		if err := os.WriteFile(filepath.Join(p, ".gitignore"), []byte(".env\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write := func(val string) {
		if err := os.WriteFile(filepath.Join(a, ".env"), []byte(val), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(root, verb string) Result {
		results, e := Run(root, Request{Verb: verb, Paths: []string{".env"}})
		if e != nil || len(results) != 1 || results[0].Error != "" {
			t.Fatalf("%s: %v %+v", verb, e, results)
		}
		return results[0]
	}
	write("A")
	run(a, "add")
	run(b, "pull")
	p, e := Discover(b, false)
	if e != nil {
		t.Fatal(e)
	}
	id, e := identifier(p.State, "id", false)
	if e != nil {
		t.Fatal(e)
	}
	write("B")
	v := run(a, "push")
	write("C")
	latest := run(a, "push")
	reject := func(eventVersion Result) {
		results, e := Run(b, Request{Verb: "pull", Paths: []string{".env"}, incoming: &event{eventVersion, id, p.ID, "safe"}})
		if e != nil || len(results) != 1 || results[0].Error == "" {
			t.Fatalf("expected rejection: %v %+v", e, results)
		}
		local, e := Read(b, ".env")
		if e != nil || string(local.Data) != "A" {
			t.Fatal("overwrote recipient")
		}
	}
	reject(v)
	if _, e := Configure(p, "manual", false, false); e != nil {
		t.Fatal(e)
	}
	reject(latest)
	if _, e := Configure(p, "safe", false, false); e != nil {
		t.Fatal(e)
	}
	dir, e := cacheDir(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = Replace(dir, id, Snapshot{}, NewSnapshot([]byte("!"+p.Root), 0600)); e != nil {
		t.Fatal(e)
	}
	reject(latest)
}
