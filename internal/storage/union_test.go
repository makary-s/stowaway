package storage

import (
	"os"
	"path/filepath"
	"testing"

	"stowaway/internal/filesystem"
)

// Reopen the catalog at each interruption boundary, including the window
// after installing both links but before removing the journal.
func TestResumeDirectoryMerge(t *testing.T) {
	for step, name := range []string{"staged", "published", "redirected", "linked", "rolled back"} {
		t.Run(name, func(t *testing.T) {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			root, dir := t.TempDir(), t.TempDir()
			const key = "settings"
			p, err := Open(dir, "", "project")
			check(err)
			check(os.MkdirAll(p.meta, 0700))
			work := filepath.Join(root, key)
			snap := filepath.Join(p.projectRoot("default"), "files", key)
			content, err := p.prepareContent("default", key, true)
			check(err)
			stage := filepath.Join(p.meta, ".stowaway-123", "entry")
			for _, path := range []string{work, snap, stage} {
				check(os.MkdirAll(path, 0700))
			}
			for file, source := range map[string]string{"local": work, "shared": snap} {
				for _, path := range []string{stage, source} {
					check(os.WriteFile(filepath.Join(path, file), []byte(file), 0600))
				}
			}
			var policy filesystem.PathPolicy
			version := func(path string) string {
				t.Helper()
				v, err := policy.TreeVersion(path, false)
				check(err)
				return v
			}
			record := filesystem.UnionRecord{Stage: ".stowaway-123", Local: version(work), Shared: version(snap), Result: version(stage)}
			oldFiles := filepath.Join(p.meta, ".stowaway-234", "entry")
			oldWork := filepath.Join(root, ".stowaway-345", "entry")
			rolledBack := name == "rolled back"
			if rolledBack {
				check(os.RemoveAll(stage))
			} else if step >= 1 {
				check(os.Rename(stage, content))
			}
			target, err := filepath.Rel(filepath.Dir(snap), content)
			check(err)
			if !rolledBack && step >= 2 {
				record.SharedBackup = ".stowaway-234"
				check(os.Mkdir(filepath.Dir(oldFiles), 0700))
				check(os.Rename(snap, oldFiles))
				check(os.Symlink(target, snap))
			}
			if !rolledBack && step >= 3 {
				record.LocalBackup = ".stowaway-345"
				check(os.Mkdir(filepath.Dir(oldWork), 0700))
				check(os.Rename(work, oldWork))
				check(os.Symlink(content, work))
			}
			check(p.saveJSON(unionName, unionJournal{Project: "project", Store: "default", Key: key, Work: work, UnionRecord: record}))
			reopened, err := Open(dir, "", "project")
			check(err)
			allowed := func(string, bool) error { return nil }
			if !reopened.UnionPending() || reopened.ResumeUnion(t.TempDir(), policy, allowed) == nil {
				t.Fatal("resumed in another checkout")
			}
			for _, path := range []string{work, snap, content, stage, oldFiles, oldWork} {
				info, err := os.Lstat(path)
				if os.IsNotExist(err) {
					continue
				}
				check(err)
				if !info.IsDir() {
					continue
				}
				edit := filepath.Join(path, "edit")
				check(os.WriteFile(edit, []byte("changed"), 0600))
				if reopened.ResumeUnion(root, policy, allowed) == nil || !reopened.UnionPending() {
					t.Fatalf("accepted edits to %s", path)
				}
				if data, err := os.ReadFile(edit); err != nil || string(data) != "changed" {
					t.Fatalf("lost edit in %s", path)
				}
				check(os.Remove(edit))
			}
			check(reopened.ResumeUnion(root, policy, allowed))
			check(reopened.Reload())
			if reopened.UnionPending() {
				t.Fatal("journal survived recovery")
			}
			if rolledBack {
				if version(work) != record.Local || version(snap) != record.Shared {
					t.Fatal("changed originals after rollback")
				}
				return
			}
			if !filesystem.PointsTo(work, content) || !filesystem.PointsTo(snap, target) || version(content) != record.Result {
				t.Fatal("incomplete directory merge")
			}
		})
	}
}
