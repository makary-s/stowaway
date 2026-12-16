package link

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"stowaway/internal/commands/internal/execution"
)

func TestUseLocalKeepsConcurrentSave(t *testing.T) {
	for _, save := range []string{"rename", "in-place", "during rollback"} {
		t.Run(save, func(t *testing.T) {
			dir := t.TempDir()
			work := filepath.Join(dir, "local")
			staged := filepath.Join(dir, "staged")
			a := plan{work: work, source: work, snap: filepath.Join(dir, "shared")}
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(os.WriteFile(work, []byte("local"), 0600))
			check(os.WriteFile(staged, []byte("local"), 0600))
			check(os.WriteFile(a.snap, []byte("first"), 0600))
			stamp := time.Unix(1700000000, 0)
			check(os.Chtimes(a.snap, stamp, stamp))
			check(os.Chtimes(staged, stamp, stamp))
			previous, err := os.Lstat(a.snap)
			check(err)
			published, err := os.Lstat(staged)
			check(err)
			comparison, err := a.comparison(work, strings.NewReader("first"), previous.Mode())
			check(err)
			token := comparison.Version
			check(a.checkVersion(token, staged, a.snap))

			want := map[string]string{work: "local", a.snap: "saved"}
			switch save {
			case "rename":
				editor := filepath.Join(dir, "editor")
				check(os.WriteFile(editor, []byte("saved"), 0600))
				check(os.Rename(editor, a.snap))
			case "in-place":
				// Same size and timestamp, as on a coarse-grained filesystem.
				check(os.WriteFile(a.snap, []byte("saved"), 0600))
				check(os.Chtimes(a.snap, stamp, stamp))
			case "during rollback":
				// Model an edit to the new inode visible immediately after exchange.
				check(os.WriteFile(staged, []byte("saved"), 0600))
				check(os.Chtimes(staged, stamp, stamp))
				want[a.snap], want[staged] = "first", "saved"
			}
			discard, err := a.swapSnapshot(staged, token, previous, published)
			if !errors.Is(err, execution.ErrStale) {
				t.Fatalf("expected stale version, got %v", err)
			}
			if discard {
				check(os.Remove(staged))
			} else if !strings.Contains(err.Error(), staged) {
				t.Fatalf("missing recovery path in %v", err)
			}
			for path, contents := range want {
				got, err := os.ReadFile(path)
				check(err)
				if string(got) != contents {
					t.Fatalf("%s: got %q, want %q", path, got, contents)
				}
			}
		})
	}
}
