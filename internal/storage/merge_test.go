package storage

import (
	"os"
	"path/filepath"

	"testing"

	"stowaway/internal/filesystem"
)

// Reject edits after planning, then simulate process death between
// publishing the snapshots and their directory records.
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
		check(project.PublishDirectory("default", "settings", func() error { return os.Mkdir(content, 0700) }))
		check(os.WriteFile(filepath.Join(content, "first"), []byte("original"), 0600))
	}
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
	if !filesystem.PointsTo(filepath.Dir(file), a) {
		t.Fatal("old root no longer redirects to the merged project")
	}
	check(reopened.ResumeMerge())
	check(reopened.Reload())
	if reopened.PendingMerge() {
		t.Fatal("merge still pending")
	}
	for path, key := range map[string]string{file: "file", content: "settings"} {
		owner, err := reopened.SnapshotOwner(path, key)
		check(err)
		if owner != "default" {
			t.Errorf("lost previous link to %s", path)
		}
	}
}
