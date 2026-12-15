package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"stowaway/internal/filesystem"
)

var ErrBusy = errors.New("Storage is locked by another writer. Wait for it to finish, then retry. Leave writer.lock in place.")

func (p *Catalog) Lock() (*os.File, error) {
	if err := filesystem.CheckDirectories(p.directory, p.meta); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(p.meta, 0700); err != nil {
		return nil, err
	}
	// Removing the file could leave two writers holding locks on different inodes.
	path := filepath.Join(p.meta, "writer.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("invalid lock file %s", path)
	}
	if err == nil {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	}
	if err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return f, nil
}
