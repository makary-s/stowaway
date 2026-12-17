package core

import "golang.org/x/sys/unix"

func installAt(src int, from string, dst int, to string, create bool) error {
	flags := uint(unix.RENAME_EXCHANGE)
	if create {
		flags = unix.RENAME_NOREPLACE
	}
	return unix.Renameat2(src, from, dst, to, flags)
}
