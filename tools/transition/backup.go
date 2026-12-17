// The backup is independent of the live data. Include forgotten history and
// symlinks literally, never traversing a legacy redirect.
package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func inventory(root string) (map[string]string, error) {
	entries := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
			return fmt.Errorf("unexpected owner at %q", path)
		}
		key, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := fmt.Sprintf("%o:", info.Mode())
		switch {
		case info.IsDir():
		case info.Mode().IsRegular():
			f, e := os.Open(path)
			if e != nil {
				return e
			}
			h := sha256.New()
			_, e = io.Copy(h, f)
			f.Close()
			if e != nil {
				return e
			}
			value += fmt.Sprintf("%x", h.Sum(nil))
		case info.Mode()&os.ModeSymlink != 0:
			target, e := os.Readlink(path)
			if e != nil {
				return e
			}
			value += target
		default:
			return fmt.Errorf("unsupported entry at %q", path)
		}
		entries[key] = value
		return nil
	})
	return entries, err
}

func backup(old, dir string, create bool) error {
	info, err := os.Lstat(dir)
	if create && os.IsNotExist(err) {
		if err = os.Mkdir(dir, 0700); err != nil {
			return err
		}
		info, err = os.Lstat(dir)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return errors.New("expected a private backup directory")
	}
	target := filepath.Join(dir, "v1")
	if _, err = os.Lstat(target); create && os.IsNotExist(err) {
		tmp, e := os.MkdirTemp(dir, "snapshot-")
		if e != nil {
			return e
		}
		stage := filepath.Join(tmp, "v1")
		if e = exec.Command("/bin/cp", "-pPR", old, stage).Run(); e != nil {
			return fmt.Errorf("backup failed, inspect %s: %w", tmp, e)
		}
		if e = os.Rename(stage, target); e != nil {
			return e
		}
		if e = os.Remove(tmp); e != nil {
			return e
		}
	}
	src, err := inventory(old)
	if err != nil {
		return err
	}
	dst, err := inventory(target)
	if err != nil {
		return err
	}
	if !maps.Equal(src, dst) {
		return errors.New("legacy data differs from backup; preserve both and reconcile before continuing")
	}
	for key := range src {
		a, err := os.Lstat(filepath.Join(old, key))
		if err != nil {
			return err
		}
		b, err := os.Lstat(filepath.Join(target, key))
		if err != nil {
			return err
		}
		if os.SameFile(a, b) {
			return errors.New("backup is not independent")
		}
	}
	return nil
}
