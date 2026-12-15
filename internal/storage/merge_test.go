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
	// The relative redirect must remain valid in either project root.
	redirect, err := old.slot("default", "settings/first", true)
	check(err)
	redirect = filepath.Join(redirect, "file")
	target, err := filepath.Rel(filepath.Dir(redirect), filepath.Join(content, "first"))
	check(err)
	check(os.Symlink(filepath.Join(content, "first"), redirect))
	if _, err := planRoot(old.projectRoot("default"), catalog.projectRoot("default"), nil); err == nil {
		t.Fatal("accepted an absolute redirect")
	}
	check(os.Remove(redirect))
	check(os.Symlink(target, redirect))
	empty, err := catalog.slot("default", "settings/first", true)
	check(err)
	conflict := filepath.Join(empty, "file")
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
	data, err := os.ReadFile(redirect)
	check(err)
	if string(data) != "original" {
		t.Fatal("lost access through a merged file link")
	}
	for path, key := range map[string]string{file: "file", content: "settings", redirect: "settings/first"} {
		owner, err := reopened.SnapshotOwner(path, key)
		check(err)
		if owner != "default" {
			t.Errorf("lost previous link to %s", path)
		}
	}
}
