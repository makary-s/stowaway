package filesystem

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnionKeepsManagedFilesAndUniqueEntries(t *testing.T) {
	base := t.TempDir()
	work, snap := filepath.Join(base, "work"), filepath.Join(base, "files", "settings")
	content := filepath.Join(base, "directories", "slot", "content")
	if err := os.MkdirAll(filepath.Dir(content), 0700); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{work, snap} {
		writeTree(t, root, "same")
	}
	target := filepath.Join(snap, "settings")
	if err := os.WriteFile(target, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(work, "settings")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(work, "nested/local"), filepath.Join(snap, "nested/shared")} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := policy.PlanUnion(work, snap, nil); !errors.Is(err, ErrTreeSymlink) {
		t.Fatalf("unverified link accepted: %v", err)
	}
	plan, err := policy.PlanUnion(work, snap, func(key, link string) (bool, error) {
		return key == "settings" && link == target, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.ApplyUnion(work, snap, content, base, plan, UnionJournal{Commit: func() error { return nil }, Save: func(record UnionRecord) error {
		if record.SharedBackup != "" {
			return nil
		}
		staged := filepath.Join(base, record.Stage, "entry")
		if versionOfTree(t, staged) != record.Result {
			t.Fatal("journal does not identify the staged tree")
		}
		if _, err := os.Lstat(content); !os.IsNotExist(err) {
			t.Fatal("published before journal")
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if !PointsTo(work, content) || !PointsTo(snap, "../directories/slot/content") {
		t.Fatal("working directory or existing file links were not redirected")
	}
	entries, _, err := policy.TreeEntries(content)
	if err != nil || len(entries) != 7 || entries["settings"].Mode != 0600 ||
		!entries["nested/local"].Mode.IsDir() || !entries["nested/shared"].Mode.IsDir() {
		t.Fatalf("merged tree: %v (%v)", entries, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "private" {
		t.Fatalf("old target changed: %q, %v", data, err)
	}
}

func TestUnionConflictAndChangedWorkingTree(t *testing.T) {
	base := t.TempDir()
	work, snap := filepath.Join(base, "work"), filepath.Join(base, "snap")
	local := writeTree(t, work, "local")
	old := writeTree(t, snap, "shared")
	if _, err := policy.PlanUnion(work, snap, nil); err == nil || !strings.Contains(err.Error(), "nested/command") {
		t.Fatalf("missing conflict: %v", err)
	}
	if versionOfTree(t, work) != local || versionOfTree(t, snap) != old {
		t.Fatal("conflict changed one of the inputs")
	}
	if err := os.Remove(filepath.Join(work, "nested/command")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "local"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	plan, err := policy.PlanUnion(work, snap, nil)
	if err != nil {
		t.Fatal(err)
	}
	stage, content := filepath.Join(base, "stage"), filepath.Join(base, "content")
	version := writeTree(t, stage, "shared")
	edited := writeTree(t, work, "concurrent edit")
	err = policy.publishUnion(stage, stage, content, version, plan, UnionJournal{Save: func(UnionRecord) error { return nil }, Commit: func() error { return nil }})
	if err == nil || TreeCommitted(err) || versionOfTree(t, work) != edited || versionOfTree(t, snap) != old {
		t.Fatalf("failed to restore both versions: %v", err)
	}
	if _, err := os.Lstat(content); !os.IsNotExist(err) {
		t.Fatalf("failed merge left a published directory: %v", err)
	}
}
