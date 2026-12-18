package core

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func compare(r *Result, shared, local Snapshot, name string, stat bool) error {
	r.Diff = ""
	if r.Status == "linked" || shared.Hash == local.Hash {
		return nil
	}
	if local.Link != "" {
		r.Diff = fmt.Sprintf("Broken link %s\n", diffPath(name))
		return nil
	}
	var out strings.Builder
	tree := shared.Tree != nil || local.Tree != nil
	if !tree || shared.Mode != local.Mode || shared.Hash == "" || local.Hash == "" {
		if err := writeChange(&out, shared, local, name, tree, stat); err != nil {
			return err
		}
	}
	for _, key := range changedEntries(shared, local) {
		if err := writeChange(&out, shared.Tree[key], local.Tree[key], filepath.Join(name, key), true, stat); err != nil {
			return err
		}
	}
	r.Diff = out.String()
	return nil
}

func diffPath(path string) string {
	if strings.IndexFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return strconv.Quote(path)
	}
	return path
}

func writeChange(out *strings.Builder, a, b Snapshot, name string, tree, stat bool) error {
	code := "M"
	switch {
	case a.Hash == "":
		code = "A"
	case b.Hash == "":
		code = "D"
	}
	mode := ""
	if code == "M" && a.Mode != b.Mode {
		mode = fmt.Sprintf("  mode %04o -> %04o", a.Mode.Perm(), b.Mode.Perm())
		if a.Mode.IsDir() != b.Mode.IsDir() {
			mode = fmt.Sprintf("  %s -> %s", a.Mode, b.Mode)
		}
	}
	if tree || stat || mode != "" || code != "M" {
		fmt.Fprintf(out, "%s %s%s", code, diffPath(name), mode)
		if !stat {
			out.WriteByte('\n')
		}
	}
	if tree && !stat {
		return nil
	}
	if bytes.Equal(a.Data, b.Data) {
		if stat {
			out.WriteByte('\n')
		}
		return nil
	}
	if !utf8.Valid(a.Data) || !utf8.Valid(b.Data) || bytes.IndexByte(a.Data, 0) >= 0 || bytes.IndexByte(b.Data, 0) >= 0 {
		if stat {
			out.WriteString("  binary\n")
		} else {
			fmt.Fprintf(out, "Binary files %s and %s differ\n", diffPath("shared/"+name), diffPath("local/"+name))
		}
		return nil
	}
	hunks, err := unifiedHunks(a.Data, b.Data)
	if err != nil {
		return err
	}
	if !stat {
		fmt.Fprintf(out, "--- %s\n+++ %s\n", diffPath("shared/"+name), diffPath("local/"+name))
		out.Write(hunks)
		return nil
	}
	var added, removed int
	for line := range bytes.SplitSeq(hunks, []byte{'\n'}) {
		if len(line) > 0 {
			switch line[0] {
			case '+':
				added++
			case '-':
				removed++
			}
		}
	}
	fmt.Fprintf(out, "  +%d -%d\n", added, removed)
	return nil
}

func unifiedHunks(a, b []byte) ([]byte, error) {
	// Compare the validated snapshots, even if a worktree changes during diff.
	dir, err := os.MkdirTemp("", "stowaway-diff-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	left, right := filepath.Join(dir, "shared"), filepath.Join(dir, "local")
	if err := os.WriteFile(left, a, 0600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(right, b, 0600); err != nil {
		return nil, err
	}
	cmd := exec.Command("/usr/bin/diff", "-au", "shared", "local")
	cmd.Dir = dir
	cmd.Env = []string{"LC_ALL=C"}
	data, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return nil, fmt.Errorf("cannot compare snapshots with /usr/bin/diff: %v", err)
	}
	// Strip temporary names and timestamps before returning any output.
	_, rest, _ := bytes.Cut(data, []byte{'\n'})
	_, hunks, _ := bytes.Cut(rest, []byte{'\n'})
	if !bytes.HasPrefix(hunks, []byte("@@ ")) {
		return nil, errors.New("unexpected unified diff format")
	}
	return hunks, nil
}
