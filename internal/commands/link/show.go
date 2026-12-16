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
	"stowaway/internal/selection"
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
	p, err := execution.Inspect(false)
	if err != nil {
		return 2, err
	}
	key, err := selection.Path(p.Root, p.Scope, args[0])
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
	f, sharedInfo, err := filesystem.OpenRegular(snap)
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
		Target        string `json:"target,omitempty"`
		fileComparison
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
			reply.Target = a.link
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
		reply.fileComparison, err = a.comparison(a.source, bytes.NewReader(reply.Content), sharedInfo.Mode())
		if err != nil {
			return 2, err
		}
	}
	if err = execution.WriteJSON(reply); err != nil {
		return 2, err
	}
	return 0, nil
}

type fileComparison struct {
	Version    string `json:"version,omitempty"`
	LocalHash  string `json:"localHash,omitempty"`
	LocalMode  string `json:"localMode,omitempty"`
	SharedMode string `json:"sharedMode,omitempty"`
}

// Bind both files' bytes and permissions to their paths, including an
// external link's target. A comparison from another worktree is not reusable.
func (a plan) comparison(local string, shared io.Reader, sharedMode os.FileMode) (fileComparison, error) {
	f, info, err := filesystem.OpenRegular(local)
	if err != nil {
		return fileComparison{}, err
	}
	defer f.Close()
	digest := sha256.New()
	if _, err = io.Copy(digest, f); err != nil {
		return fileComparison{}, err
	}
	localHash := hex.EncodeToString(digest.Sum(nil))
	digest.Reset()
	fmt.Fprintf(digest, "stowaway-v2\x00%s\x00%s\x00%s\x00%s\x00%s\x00%o\x00%o\x00", a.work, a.source, a.link, a.snap, localHash, info.Mode().Perm(), sharedMode.Perm())
	if _, err = io.Copy(digest, shared); err != nil {
		return fileComparison{}, err
	}
	return fileComparison{
		Version:    hex.EncodeToString(digest.Sum(nil)),
		LocalHash:  localHash,
		LocalMode:  fmt.Sprintf("%04o", info.Mode().Perm()),
		SharedMode: fmt.Sprintf("%04o", sharedMode.Perm()),
	}, nil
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
	comparison, err := a.comparison(local, f, before.Mode())
	if err != nil {
		return err
	}
	if comparison.Version != expected || !unchanged(shared, before) {
		return execution.ErrStale
	}
	return nil
}
