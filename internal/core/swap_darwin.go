package core

import "golang.org/x/sys/unix"

func installAt(src int, from string, dst int, to string, create bool) error {
	flags := uint32(unix.RENAME_SWAP)
	if create {
		flags = unix.RENAME_EXCL
	}
	return unix.RenameatxNp(src, from, dst, to, flags)
}
