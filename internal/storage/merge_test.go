package storage

import (
	"os"
	"path/filepath"
	"testing"

	"stowaway/internal/filesystem"
)

// Simulate process death after the project redirect but before saving the index.
func TestResumeMerge(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	const a = "git%2Fproject%2Faaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const b = "git%2Fproject%2Fbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	catalog, err := Open(dir, "", a)
	check(err)
	old, err := Open(dir, "", b)
	check(err)
	check(os.MkdirAll(catalog.meta, 0700))
	file, err := old.SnapshotPath("default", "file", true)
	check(err)
	check(os.WriteFile(file, []byte("file"), 0600))
	var content string
	for _, project := range []*Catalog{catalog, old} {
		content, err = project.DirectoryPath("default", "settings", true)
		check(err)
		check(os.Mkdir(content, 0700))
		check(os.WriteFile(filepath.Join(content, "first"), []byte("original"), 0600))
	}
	// A worktree still points through files/settings after a directory merge.
	redirect := filepath.Join(filepath.Dir(file), "settings")
	target, err := filepath.Rel(filepath.Dir(redirect), content)
	check(err)
	check(os.Symlink(content, redirect))
	if _, err := planRoot(old.projectRoot("default"), catalog.projectRoot("default"), nil); err == nil {
		t.Fatal("accepted an absolute redirect that would point back into the old project")
	}
	check(os.Remove(redirect))
	check(os.Symlink(target, redirect))
	// Each project has a redirect where the other retained empty parents
	// after forgetting an individual file.
	empty := filepath.Join(catalog.projectRoot("default"), "files", "settings", "sub")
	check(os.MkdirAll(empty, 0700))
	reverse, err := catalog.DirectoryPath("default", "preferences", true)
	check(err)
	check(os.Mkdir(reverse, 0700))
	check(os.WriteFile(filepath.Join(reverse, "item"), []byte("second"), 0600))
	back := filepath.Join(catalog.projectRoot("default"), "files", "preferences")
	rel, err := filepath.Rel(filepath.Dir(back), reverse)
	check(err)
	check(os.Symlink(rel, back))
	check(os.MkdirAll(filepath.Join(filepath.Dir(file), "preferences", "nested"), 0700))
	conflict := filepath.Join(empty, "kept")
	check(os.WriteFile(conflict, []byte("keep"), 0600))
	if _, err := planRoot(old.projectRoot("default"), catalog.projectRoot("default"), nil); err == nil {
		t.Fatal("accepted a redirect over a stored file")
	}
	check(os.Remove(conflict))
	catalog.other = old
	plan, err := catalog.planMerge()
	check(err)
	catalog.identity.Pending = plan
	catalog.identity.Repositories["bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"] = b
	check(catalog.saveJSON(indexName, catalog.identity))
	extra := filepath.Join(content, "second")
	check(os.WriteFile(extra, []byte("new"), 0600))
	reopened, err := Open(dir, "", a)
	check(err)
	if err := reopened.ResumeMerge(); err == nil {
		t.Fatal("merged an edited whole directory")
	}
	check(os.Remove(extra))
	check(mergeRoot(catalog.meta, filepath.Join(dir, "default", b), filepath.Join(dir, "default", a), plan.Roots["default"]))
	if !filesystem.PointsTo(old.projectRoot("default"), a) {
		t.Fatal("old root no longer redirects to the merged project")
	}
	check(reopened.ResumeMerge())
	check(reopened.Reload())
	if reopened.PendingMerge() {
		t.Fatal("merge still pending")
	}
	data, err := os.ReadFile(filepath.Join(redirect, "first"))
	check(err)
	if string(data) != "original" {
		t.Fatal("lost access through a merged file link")
	}
	data, err = os.ReadFile(filepath.Join(back, "item"))
	check(err)
	if string(data) != "second" {
		t.Fatal("lost the destination redirect")
	}
	for path, key := range map[string]string{file: "file", content: "settings", filepath.Join(redirect, "first"): "settings/first"} {
		owner, err := reopened.SnapshotOwner(path, key)
		check(err)
		if owner != "default" {
			t.Errorf("lost previous link to %s", path)
		}
	}
}
