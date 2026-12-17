package core

import (
	"os"
	"testing"
)

func TestMerge(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	text := func(s string) Snapshot { return NewSnapshot([]byte(s), 0640) }
	base := text("a\nb\nc\n")
	local := text("local secret\nb\nc\n")
	shared := text("a\nb\nshared secret\n")
	got, err := Merge(local, base, shared)
	if err != nil || got.Hash != text("local secret\nb\nshared secret\n").Hash {
		t.Fatalf("clean merge: %v, %q", err, got.Data)
	}
	for name, input := range map[string]Snapshot{
		"conflict": text("other secret\nb\nc\n"),
		"missing":  {},
		"link":     LinkSnapshot("outside"),
		"tree":     {Hash: "tree", Mode: os.ModeDir | 0640, Tree: map[string]Snapshot{}},
		"mode":     NewSnapshot(shared.Data, 0600),
		"binary":   text("a\nb\nshared\x00\n"),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Merge(local, base, input)
			if err == nil || got.Hash != "" || len(got.Data) != 0 {
				t.Fatal("unsafe merge returned output")
			}
		})
	}
	t.Setenv("PATH", temp)
	if got, err := Merge(local, base, shared); err == nil || got.Hash != "" {
		t.Fatal("merged without Git")
	}
	if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
		t.Fatalf("temporary files remain: %v, %v", entries, err)
	}
}
