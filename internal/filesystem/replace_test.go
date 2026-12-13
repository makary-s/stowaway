package filesystem

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDisplacedEditSurvives(t *testing.T) {
	dir := t.TempDir()
	work, snap := filepath.Join(dir, "work"), filepath.Join(dir, "snap")
	if err := os.WriteFile(work, []byte("new edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snap, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	err := InstallLink(work, snap, func(path string) bool { same, e := Identical(path, snap); return e == nil && same })
	if err == nil {
		t.Fatal("overwrote a concurrent edit")
	}
	data, err := os.ReadFile(work)
	if err != nil || string(data) != "new edit" {
		t.Fatalf("working file: %q, %v", data, err)
	}
}

func TestMaterializeNeverReplacesUnexpectedEntry(t *testing.T) {
	dir := t.TempDir()
	work, snap := filepath.Join(dir, "work"), filepath.Join(dir, "snap")
	if err := os.WriteFile(work, []byte("new edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snap, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, previous := range []string{"", snap} {
		if err := Materialize(snap, work, previous); err == nil {
			t.Fatal("unexpected success")
		}
		data, err := os.ReadFile(work)
		if err != nil || string(data) != "new edit" {
			t.Fatalf("working file: %q, %v", data, err)
		}
	}
}

func TestIncompleteCopyNeverPublished(t *testing.T) {
	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	failed := errors.New("interrupted copy")
	for _, create := range []bool{true, false} {
		if !create {
			if err := os.Symlink("original", work); err != nil {
				t.Fatal(err)
			}
		}
		err := install(work, func(path string) error {
			if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
				return err
			}
			return failed
		}, nil, create)
		if !errors.Is(err, failed) {
			t.Fatal(err)
		}
		if create {
			if _, err := os.Lstat(work); !os.IsNotExist(err) {
				t.Fatal("partial file was published")
			}
		} else if !PointsTo(work, "original") {
			t.Fatal("lost original link")
		}
	}
}
