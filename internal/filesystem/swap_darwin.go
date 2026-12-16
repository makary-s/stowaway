package filesystem

import "golang.org/x/sys/unix"

func Exchange(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) }
func moveNew(a, b string) error  { return unix.RenamexNp(a, b, unix.RENAME_EXCL) }

func MoveNewAt(src int, from string, dst int, to string) error {
	return unix.RenameatxNp(src, from, dst, to, unix.RENAME_EXCL)
}
