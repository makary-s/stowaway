package filesystem

import "golang.org/x/sys/unix"

func exchange(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) }
func moveNew(a, b string) error  { return unix.RenamexNp(a, b, unix.RENAME_EXCL) }
