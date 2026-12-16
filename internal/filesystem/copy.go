package filesystem

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func RequireFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("Expected an ordinary file: %s", path)
	}
	return nil
}

// OpenRegular opens a regular file without following a final symlink or blocking on a FIFO.
func OpenRegular(path string) (*os.File, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("expected a regular file: %s", path)
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

func Identical(a, b string) (bool, error) {
	x, xi, err := OpenRegular(a)
	if err != nil {
		return false, err
	}
	defer x.Close()
	y, yi, err := OpenRegular(b)
	if err != nil {
		return false, err
	}
	defer y.Close()
	if xi.Mode().Perm() != yi.Mode().Perm() || xi.Size() != yi.Size() {
		return false, nil
	}
	var left, right [16384]byte
	for {
		n, e := io.ReadFull(x, left[:])
		m, f := io.ReadFull(y, right[:])
		if e != nil && e != io.EOF && e != io.ErrUnexpectedEOF {
			return false, e
		}
		if f != nil && f != io.EOF && f != io.ErrUnexpectedEOF {
			return false, f
		}
		if n != m || !bytes.Equal(left[:n], right[:m]) {
			return false, nil
		}
		if e != nil {
			return true, nil
		}
	}
}

// Only the fully written copy is published at a user-visible path.
func CopyNew(src, dst string) error {
	in, info, err := OpenRegular(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return copyRegular(in, info, dst)
}

func copyRegular(in io.Reader, info os.FileInfo, dst string) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(info.Mode().Perm())
	}
	return errors.Join(err, out.Close())
}
