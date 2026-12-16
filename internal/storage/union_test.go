package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"stowaway/internal/filesystem"
)

// Reopen after publishing any subset of the redirects, including a kill
// between a single exchange and the installation of the working link.
func TestResumeDirectoryMerge(t *testing.T) {
	for step, name := range []string{"staged", "published", "partial", "redirected", "linked"} {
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
			check(os.Mkdir(work, 0700))
			check(os.WriteFile(filepath.Join(work, "local"), []byte("local"), 0600))
			content, err := p.prepareContent("default", key, true)
			check(err)
			files := map[string]string{}
			names := []string{"first", "sub/second"}
			for _, name := range names {
				path, err := p.SnapshotPath("default", filepath.Join(key, name), true)
				check(err)
				check(os.Mkdir(filepath.Dir(path), 0700))
				check(os.WriteFile(path, []byte(name), 0600))
				files[name] = path
			}
			var policy filesystem.PathPolicy
			plan, err := policy.PlanUnion(work, files, nil)
			check(err)
			j := unionJournal{Project: "project", Store: "default", Key: key, Work: work, Files: names}
			writer := p.unionWriter(j)
			stopped := errors.New("stop before publication")
			// Pause just after staging without letting the normal cleanup run.
			var record filesystem.UnionRecord
			capture := filesystem.UnionJournal{}
			capture.Save = func(r filesystem.UnionRecord) error {
				stage := filepath.Join(p.meta, r.Stage, "entry")
				r.Stage = ".stowaway-test"
				check(os.Mkdir(filepath.Join(p.meta, r.Stage), 0700))
				check(os.Rename(stage, filepath.Join(p.meta, r.Stage, "entry")))
				record = r
				return stopped
			}
			if err := policy.ApplyUnion(work, files, content, p.meta, plan, capture); !errors.Is(err, stopped) {
				t.Fatalf("unexpected staging result: %v", err)
			}
			stage := filepath.Join(p.meta, record.Stage, "entry")
			if step >= 1 {
				check(os.Rename(stage, filepath.Dir(content)))
			}
			for i, name := range names {
				if step < 2+i {
					break
				}
				path := files[name]
				target, err := filepath.Rel(filepath.Dir(path), filepath.Join(content, name))
				check(err)
				check(os.Rename(path, stage+"-"+strconv.Itoa(i)))
				check(os.Symlink(target, path))
			}
			oldWork := filepath.Join(root, ".stowaway-345", "entry")
			if step >= 4 {
				record.LocalBackup = ".stowaway-345"
				check(os.Mkdir(filepath.Dir(oldWork), 0700))
				check(os.Rename(work, oldWork))
				check(os.Symlink(content, work))
			}
			check(writer.Save(record))
			reopened, err := Open(dir, "", "project")
			check(err)
			allowed := func(string, bool) error { return nil }
			if !reopened.UnionPending() || reopened.ResumeUnion(t.TempDir(), policy, allowed) == nil {
				t.Fatal("resumed in another checkout")
			}
			for _, path := range []string{work, content, stage, oldWork, files["first"], files["sub/second"], stage + "-0", stage + "-1"} {
				info, err := os.Lstat(path)
				if os.IsNotExist(err) || err == nil && info.Mode()&os.ModeSymlink != 0 {
					continue
				}
				check(err)
				edit := path
				var previous []byte
				if info.IsDir() {
					edit = filepath.Join(path, "edit")
				} else {
					previous, err = os.ReadFile(path)
					check(err)
				}
				check(os.WriteFile(edit, []byte("changed"), 0600))
				if reopened.ResumeUnion(root, policy, allowed) == nil || !reopened.UnionPending() {
					t.Fatalf("accepted edits to %s", path)
				}
				if data, err := os.ReadFile(edit); err != nil || string(data) != "changed" {
					t.Fatalf("lost edit in %s", path)
				}
				if info.IsDir() {
					check(os.Remove(edit))
				} else {
					check(os.WriteFile(edit, previous, 0600))
				}
			}
			check(reopened.ResumeUnion(root, policy, allowed))
			check(reopened.Reload())
			if reopened.UnionPending() || !filesystem.PointsTo(work, content) {
				t.Fatal("incomplete directory merge")
			}
			for name, path := range files {
				target, err := redirectTarget(p.projectRoot("default"), filepath.Join(key, name))
				check(err)
				if target != filepath.Join(content, name) {
					t.Fatalf("unexpected redirect %s", path)
				}
			}
		})
	}
}
