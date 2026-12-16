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
	work, snap := filepath.Join(base, "work"), filepath.Join(base, "stored")
	content := filepath.Join(base, "shared", "work", ".stowaway", "work")
	if err := os.MkdirAll(filepath.Dir(filepath.Dir(content)), 0700); err != nil {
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
	if err := os.Mkdir(filepath.Join(work, "nested/local"), 0700); err != nil {
		t.Fatal(err)
	}
	remote := filepath.Join(snap, "remote")
	if err := os.WriteFile(remote, []byte("remote"), 0600); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"settings": target, "nested/command": filepath.Join(snap, "nested/command"), "nested/shared": remote}
	if _, err := policy.PlanUnion(work, files, nil); !errors.Is(err, ErrTreeSymlink) {
		t.Fatalf("unverified link accepted: %v", err)
	}
	plan, err := policy.PlanUnion(work, files, func(key, link string) (bool, error) {
		return key == "settings" && link == target, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.ApplyUnion(work, files, content, base, plan, UnionJournal{Publish: moveNew, Commit: func() error { return nil }, Save: func(record UnionRecord) error {
		if record.LocalBackup != "" {
			return nil
		}
		staged := filepath.Join(base, record.Stage, "entry")
		if versionOfTree(t, filepath.Join(staged, filepath.Base(content))) != record.Result {
			t.Fatal("journal does not identify the staged tree")
		}
		if _, err := os.Lstat(content); !os.IsNotExist(err) {
			t.Fatal("published before journal")
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if !PointsTo(work, content) || !PointsTo(target, "../shared/work/.stowaway/work/settings") {
		t.Fatal("working directory or existing file links were not redirected")
	}
	entries, _, err := policy.TreeEntries(content)
	if err != nil || len(entries) != 7 || entries["settings"].Mode != 0600 ||
		!entries["nested/local"].Mode.IsDir() || !entries["nested/shared"].Mode.IsRegular() {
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
	files := map[string]string{"nested/command": filepath.Join(snap, "nested/command")}
	if _, err := policy.PlanUnion(work, files, nil); err == nil || !strings.Contains(err.Error(), "nested/command") {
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
	plan, err := policy.PlanUnion(work, files, nil)
	if err != nil {
		t.Fatal(err)
	}
	content := filepath.Join(base, "content")
	edited := writeTree(t, work, "concurrent edit")
	err = policy.ApplyUnion(work, files, content, base, plan, UnionJournal{})
	if err == nil || TreeCommitted(err) || versionOfTree(t, work) != edited || versionOfTree(t, snap) != old {
		t.Fatalf("failed to restore both versions: %v", err)
	}
	if _, err := os.Lstat(content); !os.IsNotExist(err) {
		t.Fatalf("failed merge left a published directory: %v", err)
	}
}
