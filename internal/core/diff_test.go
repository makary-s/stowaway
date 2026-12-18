package core

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestUnifiedComparisonAndPrivateStat(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	a := NewSnapshot([]byte("unchanged\n1\n2\n3\n--old-secret\n"), 0600)
	b := NewSnapshot([]byte("unchanged\n1\n2\n3\n++new-secret\nadded-secret"), 0600)
	var r Result
	if err := compare(&r, a, b, ".env", false); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.Diff, "--- shared/.env\n+++ local/.env\n@@ ") ||
		!strings.Contains(r.Diff, "\n---old-secret\n+++new-secret\n+added-secret") ||
		strings.Contains(r.Diff, "unchanged") {
		t.Fatalf("unexpected hunks: %q", r.Diff)
	}
	if err := compare(&r, a, b, ".env", true); err != nil {
		t.Fatal(err)
	}
	report, err := json.Marshal(r)
	if err != nil || strings.Contains(string(report), "secret") || !strings.Contains(r.Diff, "+2 -1") {
		t.Fatalf("stat: %s (%v)", report, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("temporary snapshots: %v (%v)", entries, err)
	}
}

func TestDirectoryComparison(t *testing.T) {
	a := Snapshot{Hash: "a", Mode: os.ModeDir | 0700, Tree: map[string]Snapshot{
		"old":    NewSnapshot([]byte("secret\n"), 0600),
		"script": NewSnapshot(nil, 0600),
	}}
	b := Snapshot{Hash: "b", Mode: a.Mode, Tree: map[string]Snapshot{
		"new":    NewSnapshot([]byte("secret\x00"), 0600),
		"script": NewSnapshot(nil, 0700),
	}}
	var r Result
	if err := compare(&r, a, b, "tools", true); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"A tools/new", "binary", "D tools/old", "+0 -1", "M tools/script", "0600 -> 0700"} {
		if !strings.Contains(r.Diff, part) || strings.Contains(r.Diff, "secret") {
			t.Fatalf("unexpected summary: %q", r.Diff)
		}
	}
}
