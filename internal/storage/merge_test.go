package storage

import (
	"maps"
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
	check(os.Mkdir(filepath.Dir(file), 0700))
	check(os.WriteFile(file, []byte("file"), 0600))
	var content string
	for _, project := range []*Catalog{catalog, old} {
		content, err = project.DirectoryPath("default", "settings", true)
		check(err)
		check(os.Mkdir(filepath.Dir(content), 0700))
		check(os.Mkdir(content, 0700))
		check(os.WriteFile(filepath.Join(content, "first"), []byte("original"), 0600))
	}
	// The relative redirect must remain valid in either project root.
	src, dst := old.projectRoot("default"), catalog.projectRoot("default")
	redirect := entryContent(src, "settings/first")
	check(os.MkdirAll(filepath.Dir(redirect), 0700))
	target, err := filepath.Rel(filepath.Dir(redirect), filepath.Join(content, "first"))
	check(err)
	check(os.Symlink(filepath.Join(content, "first"), redirect))
	if _, err := planRoot(src, dst); err == nil {
		t.Fatal("accepted an absolute redirect")
	}
	check(os.Remove(redirect))
	check(os.Symlink(target, redirect))
	conflict := entryContent(dst, "settings/first")
	check(os.MkdirAll(filepath.Dir(conflict), 0700))
	check(os.WriteFile(conflict, []byte("keep"), 0600))
	if _, err := planRoot(src, dst); err == nil {
		t.Fatal("accepted a redirect over a stored file")
	}
	check(os.Remove(conflict))
	check(os.Remove(filepath.Dir(conflict)))

	// A shared payload must not acquire the privileges of a storage marker.
	protected := filepath.Join(content, ".stowaway")
	check(os.Mkdir(protected, 0700))
	if _, err := planRoot(src, dst); err == nil {
		t.Fatal("accepted protected metadata in a shared directory")
	}
	check(os.Remove(protected))
	history := map[string]string{"lost": "file", "other": "directory"}
	check(writeForgotten(src, history))
	check(writeForgotten(dst, map[string]string{"lost": "directory", "file": "file", "kept": "file"}))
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
	// Either kind of "lost" will produce the same union. Recovery must
	// still catch edits to the source before removing its project root.
	check(writeForgotten(src, map[string]string{"lost": "unknown", "other": "directory"}))
	if err := reopened.ResumeMerge(); err == nil {
		t.Fatal("merged an edited forgotten-path history")
	}
	check(writeForgotten(src, history))
	// Simulate a kill after publishing a slot, before writing the merged history.
	slot := entrySlot(dst, "file")
	check(os.MkdirAll(filepath.Dir(slot), 0700))
	check(filesystem.CopyTree(entrySlot(src, "file"), slot))
	check(mergeRoot(catalog.meta, filepath.Join(dir, "default", b), filepath.Join(dir, "default", a), plan.Roots["default"]))
	if !filesystem.PointsTo(old.projectRoot("default"), a) {
		t.Fatal("old root no longer redirects to the merged project")
	}
	check(reopened.ResumeMerge())
	check(reopened.Reload())
	if reopened.PendingMerge() {
		t.Fatal("merge still pending")
	}
	forgotten, err := readForgotten(dst)
	check(err)
	if !maps.Equal(forgotten, map[string]string{"lost": "unknown", "other": "directory", "kept": "file"}) {
		t.Fatalf("incorrect merged history: %v", forgotten)
	}
	check(os.Mkdir(filepath.Join(dir, "default", ".stowaway-copy-123"), 0700))
	check(os.WriteFile(filepath.Join(dir, "default", ".stowaway-forgotten-123"), []byte("{"), 0600))
	check(reopened.Create("clone", "default"))
	cloneRoot := reopened.projectRoot(reopened.ids["clone"])
	cloned, err := inspectProject(cloneRoot)
	check(err)
	if len(cloned.forgotten) != 0 || len(cloned.redirects) != 0 || len(cloned.slots) != 2 {
		t.Fatalf("clone must include only the two active entries: %+v", cloned)
	}
	check(os.WriteFile(filepath.Join(entryContent(cloneRoot, "settings"), "first"), []byte("clone edit"), 0600))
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
