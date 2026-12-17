package core

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"unicode/utf8"
)

func Merge(local, base, shared Snapshot) (result Snapshot, err error) {
	inputs := []Snapshot{local, base, shared}
	for _, file := range inputs {
		if file.Hash == "" || file.Tree != nil || file.Link != "" || file.Mode != file.Mode.Perm() {
			return Snapshot{}, errors.New("merge requires three regular files")
		}
		if file.Mode != base.Mode {
			return Snapshot{}, errors.New("file permissions changed")
		}
		if bytes.IndexByte(file.Data, 0) >= 0 || !utf8.Valid(file.Data) {
			return Snapshot{}, errors.New("cannot merge binary data")
		}
	}
	dir, err := os.MkdirTemp("", "stowaway-merge-")
	if err != nil {
		return Snapshot{}, err
	}
	defer func() {
		if e := os.RemoveAll(dir); e != nil {
			result = Snapshot{}
			err = errors.Join(err, fmt.Errorf("remove temporary merge files: %w", e))
		}
	}()
	for i, name := range []string{"local", "base", "shared"} {
		if err := os.WriteFile(filepath.Join(dir, name), inputs[i].Data, 0600); err != nil {
			return Snapshot{}, err
		}
	}
	cmd := exec.Command("git", "merge-file", "-p", "local", "base", "shared")
	cmd.Dir = dir
	// Never inherit a worktree's Git configuration, trace destinations or index.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir)}
	data, err := cmd.Output()
	if err != nil {
		// On conflict stdout contains markers and both private versions.
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() > 0 && exit.ExitCode() <= 127 {
			return Snapshot{}, errors.New("conflicting text changes")
		}
		return Snapshot{}, fmt.Errorf("git merge-file failed: %w", err)
	}
	return NewSnapshot(data, local.Mode), nil
}
