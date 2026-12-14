package link

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func NewShow(code *int) *cobra.Command {
	c := execution.Command(code, "show <file>", "Read the shared version of one file", cobra.ExactArgs(1), show)
	execution.StorageFlag(c)
	c.Flags().Bool("shared", false, "Read the shared file, even when it is missing locally")
	c.Flags().Bool("json", false, "Return base64 content and comparison metadata")
	c.Long = "Write the shared file to standard output. Its contents may include secrets. With --json, Stowaway also reads the local file or its link target for comparison."
	c.Example = "stowaway show --shared .env"
	return c
}

func show(args []string, opts execution.Options) (int, error) {
	if opts.Mode != "shared" {
		return 2, errors.New("Choose the shared version with stowaway show --shared <file>.")
	}
	p, err := worktree.Load(false)
	if err != nil {
		return 2, err
	}
	key, err := execution.Path(p.Root, args[0])
	if err != nil {
		return 2, err
	}
	if err := p.Paths.Check(key); err != nil {
		return 2, err
	}
	store, err := batch.Store(p, opts.Storage, false)
	if err != nil {
		return 2, err
	}
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return 2, err
	}
	f, _, err := filesystem.OpenRegular(snap)
	if err != nil {
		return 2, err
	}
	defer f.Close()
	if !opts.JSON {
		if _, err = io.Copy(os.Stdout, f); err != nil {
			return 2, err
		}
		return 0, nil
	}
	var reply struct {
		SchemaVersion int    `json:"schemaVersion"`
		Content       []byte `json:"content"`
		Version       string `json:"version,omitempty"`
		LocalHash     string `json:"localHash,omitempty"`
	}
	reply.SchemaVersion = 1
	reply.Content, err = io.ReadAll(f)
	if err != nil {
		return 2, err
	}
	work, info, err := p.Inspect(key)
	if err != nil {
		return 2, err
	}
	if info != nil {
		a := plan{work: work, source: work, snap: snap}
		if info.Mode()&os.ModeSymlink != 0 {
			a.link, err = os.Readlink(work)
			if err != nil {
				return 2, err
			}
			a.source, err = filepath.EvalSymlinks(work)
			if err != nil {
				return 2, err
			}
			if a.source != snap {
				if err := p.CheckTarget(a.source); err != nil {
					return 2, err
				}
			}
		}
		reply.Version, reply.LocalHash, err = a.comparison(a.source, bytes.NewReader(reply.Content))
		if err != nil {
			return 2, err
		}
	}
	if err = execution.WriteJSON(reply); err != nil {
		return 2, err
	}
	return 0, nil
}

// Bind the exact bytes shown by the editor to both paths, including an
// external link's target. A comparison from another worktree is not reusable.
func (a plan) comparison(local string, shared io.Reader) (string, string, error) {
	f, _, err := filesystem.OpenRegular(local)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	digest := sha256.New()
	if _, err = io.Copy(digest, f); err != nil {
		return "", "", err
	}
	localHash := hex.EncodeToString(digest.Sum(nil))
	digest.Reset()
	fmt.Fprintf(digest, "stowaway-v1\x00%s\x00%s\x00%s\x00%s\x00%s\x00", a.work, a.source, a.link, a.snap, localHash)
	if _, err = io.Copy(digest, shared); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), localHash, nil
}

func (a plan) checkVersion(expected, local, shared string) error {
	if expected == "" {
		return nil
	}
	f, before, err := filesystem.OpenRegular(shared)
	if err != nil {
		return err
	}
	defer f.Close()
	version, _, err := a.comparison(local, f)
	if err != nil {
		return err
	}
	// A concurrent editor can replace the snapshot by rename while we hash
	// its previous inode through the backup link.
	current, err := os.Lstat(a.snap)
	if err != nil {
		return err
	}
	if version != expected || !os.SameFile(before, current) || before.Size() != current.Size() || !before.ModTime().Equal(current.ModTime()) {
		return execution.ErrStale
	}
	return nil
}
