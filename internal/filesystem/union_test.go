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
	work, snap := filepath.Join(base, "work"), filepath.Join(base, "snap")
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
	if err := policy.ApplyUnion(work, snap, base, plan, nil); err != nil {
		t.Fatal(err)
	}
	if !PointsTo(work, snap) {
		t.Fatal("working directory was not linked")
	}
	entries, _, err := policy.TreeEntries(snap)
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
	var edited string
	err = policy.ApplyUnion(work, snap, base, plan, func(install func() error) error {
		edited = writeTree(t, work, "concurrent edit")
		return install()
	})
	if err == nil || TreeCommitted(err) || versionOfTree(t, work) != edited || versionOfTree(t, snap) != old {
		t.Fatalf("failed to restore both versions: %v", err)
	}
}
