package catalog

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"stowaway/internal/core"
)

func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTransitionCatalog(t *testing.T) {
	base := t.TempDir()
	old := filepath.Join(base, "legacy")
	newRoot := filepath.Join(base, "v2")
	project := filepath.Join(old, "default", "canonical")
	write(t, filepath.Join(old, ".stowaway/state.json"), `{"version":1,"names":[{"name":"base","id":"default"},{"name":"dev","id":".stowaway/objects/id-1"}],"defaultId":".stowaway/objects/id-1"}`)
	write(t, filepath.Join(old, ".stowaway/projects.json"), `{"version":1,"repositories":{},"origins":{},"aliases":{"alias":"canonical"}}`)
	write(t, filepath.Join(project, "forgotten.json"), `{"version":1,"entries":{"obsolete":"file"}}`)
	if err := os.Symlink("canonical", filepath.Join(old, "default", "alias")); err != nil {
		t.Fatal(err)
	}
	env := filepath.Join(old, ".stowaway/objects/id-1/canonical/shared/app/.env/.stowaway/.env")
	write(t, env, "secret")
	folder := filepath.Join(project, "shared/skills/.stowaway/skills")
	write(t, filepath.Join(folder, "nested/run"), "tool")
	if err := os.Chmod(filepath.Join(folder, "nested/run"), 0751); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(folder, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	redirect := filepath.Join(project, "shared/skills/nested/run/.stowaway/run")
	if err := os.MkdirAll(filepath.Dir(redirect), 0700); err != nil {
		t.Fatal(err)
	}
	target, err := filepath.Rel(filepath.Dir(redirect), filepath.Join(folder, "nested/run"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, redirect); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(old, "alias"); err == nil {
		t.Fatal("followed a project alias")
	}
	objects, err := Scan(old, "canonical")
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 2 || objects[0].Source != folder || objects[0].Redirects["skills/nested/run"] != redirect || objects[1].Source != env {
		t.Fatal("unexpected catalog")
	}
	// An interrupted staging directory must not become part of the project.
	write(t, filepath.Join(newRoot, ".transition-aborted/partial"), "unpublished")
	paths, err := Prepare(newRoot, "git-project", objects)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := os.ReadFile(filepath.Join(newRoot, "git-project/.default"))
	if err != nil || string(selected) != "dev" {
		t.Fatal("lost selected store", err)
	}
	for _, obj := range objects {
		path := paths[obj.Store+"/"+obj.Key]
		snap, err := core.Read(filepath.Dir(path), "data")
		if err != nil || snap.Hash != obj.Snapshot.Hash {
			t.Fatalf("payload or mode changed at %s: %v", path, err)
		}
	}
	repeat, err := Prepare(newRoot, "git-project", objects)
	if err != nil || !maps.Equal(paths, repeat) {
		t.Fatal("retry replaced targets", err)
	}
	edited := paths["dev/app/.env"]
	write(t, edited, "local edit")
	if _, err := Prepare(newRoot, "git-project", objects); err == nil {
		t.Fatal("accepted a changed destination")
	}
	if data, err := os.ReadFile(edited); err != nil || string(data) != "local edit" {
		t.Fatal("overwrote a new edit")
	}
	if data, err := os.ReadFile(env); err != nil || string(data) != "secret" {
		t.Fatal("overwrote the original")
	}
	later, err := Targets(newRoot, "git-project", objects)
	if err != nil || !maps.Equal(later, paths) {
		t.Fatal("lost edited targets", err)
	}
	write(t, filepath.Join(newRoot, "git-project/dev/files/another/.stowaway/copy"), "extra")
	if _, err := Targets(newRoot, "git-project", objects); err == nil {
		t.Fatal("accepted extra v2 data")
	}
	if err := os.Remove(filepath.Join(folder, "nested/run")); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(old, "canonical"); err == nil {
		t.Fatal("accepted a dangling merge redirect")
	}
}

func TestRejectAmbiguousInput(t *testing.T) {
	for _, entry := range []string{"default/project/entries/legacy", "default/project/shared/file/.stowaway/unexpected", ".stowaway/forget.json", ".stowaway/union.json", ".stowaway/state.json"} {
		t.Run(entry, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, entry), "unknown")
			if _, err := Scan(root, "project"); err == nil {
				t.Fatal("accepted unknown or pending data")
			}
		})
	}
}

func TestUnknownPhysicalStore(t *testing.T) {
	for _, registry := range []string{"", `{"version":1,"names":[],"defaultId":"default"}`} {
		root := t.TempDir()
		write(t, filepath.Join(root, "default/project/shared/a/.stowaway/a"), "visible")
		write(t, filepath.Join(root, ".stowaway/objects/lost/project/shared/b/.stowaway/b"), "unregistered")
		if registry != "" {
			write(t, filepath.Join(root, ".stowaway/state.json"), registry)
		}
		if objects, err := Scan(root, "project"); err == nil || len(objects) > 0 {
			t.Fatal("incomplete catalog accepted")
		}
		if _, err := Forgotten(root, "project"); err == nil {
			t.Fatal("incomplete history accepted")
		}
	}
}

func TestForgottenAcrossStores(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".stowaway/state.json"), `{"version":1,"names":[{"name":"dev","id":".stowaway/objects/store-1"}],"defaultId":"default"}`)
	write(t, filepath.Join(root, "default/project/forgotten.json"), `{"version":1,"entries":{"a":"file","app/b":"unknown"}}`)
	write(t, filepath.Join(root, ".stowaway/objects/store-1/project/forgotten.json"), `{"version":1,"entries":{"a":"directory","c":"file"}}`)
	write(t, filepath.Join(root, "default/unrelated/forgotten.json"), `{"version":1,"entries":{"other":"file"}}`)
	keys, err := Forgotten(root, "project")
	if err != nil || !slices.Equal(keys, []string{"a", "app/b", "c"}) {
		t.Fatalf("history %v: %v", keys, err)
	}
}
