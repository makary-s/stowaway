package diff

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/inspection"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "diff [path...]", "Compare local and shared versions", cobra.ArbitraryArgs, run)
	execution.StorageFlag(c)
	c.Flags().Bool("json", false, "Print a directory comparison and version as JSON")
	c.Flags().Bool("literal", false, "Treat the path literally")
	c.Long = `Compare shared and local versions. A directory shows changes by path. Select a file inside it for a text diff. Without paths, compare all local copies under this directory.

External links are followed to regular files. The output may show secrets. Working files stay unchanged. Git identity metadata may be recorded.`
	c.Example = "stowaway diff 'services/*/.env'"
	return c
}

func run(args []string, opts execution.Options) (int, error) {
	if opts.JSON && len(args) != 1 {
		return 2, errors.New("Choose one directory for diff --json.")
	}
	p, err := execution.Inspect(false)
	if err != nil {
		return 2, err
	}
	store, err := batch.Store(p, opts.Storage, false)
	if err != nil {
		return 2, err
	}
	stored, err := p.Storage.Keys(store)
	if err != nil {
		return 2, err
	}
	known := make(map[string]bool, len(stored))
	for _, key := range stored {
		known[key] = true
	}
	keys, explicit, err := inspection.Select(p, args, known, opts.Literal || opts.JSON)
	if err != nil {
		return 2, err
	}
	compared, changed := 0, 0
	var problems []string
	for _, key := range keys {
		path := output.ScopedPath(p.Scope, key)
		if err := p.Paths.Check(key); err != nil {
			problems = append(problems, err.Error())
			continue
		}
		var shared string
		if !known[key] && explicit[key] {
			parent, e := p.Storage.DirectoryOwner(key)
			if e != nil {
				return 2, e
			}
			if parent != "" {
				// The shared root can be above the current scope and absent from known.
				sharedDir, e := p.Storage.IsDirectory(store, parent)
				if e != nil {
					return 2, e
				}
				if !sharedDir {
					problems = append(problems, path+": No shared directory in "+store+".")
					continue
				}
				if owner, e := p.LinkedStore(parent); e != nil {
					return 2, e
				} else if owner == store {
					compared++
					continue
				}
				root, e := p.Storage.SnapshotPath(store, parent, false)
				if e != nil {
					return 2, e
				}
				sub, e := filepath.Rel(parent, key)
				if e != nil {
					return 2, e
				}
				shared, e = filesystem.CheckedPath(root, sub, false)
				if e != nil {
					return 2, e
				}
				known[key] = true
			}
		}
		local, info, err := p.Inspect(key)
		if err != nil {
			problems = append(problems, path+": "+err.Error())
			continue
		}
		work, link := local, ""
		if info != nil && info.Mode()&os.ModeSymlink != 0 {
			owner, err := p.LinkedStore(key)
			if err != nil {
				problems = append(problems, path+": "+err.Error())
				continue
			}
			if owner == store {
				compared++
				continue
			}
			if owner == "" && known[key] {
				link, err = os.Readlink(work)
				if err != nil {
					return 2, err
				}
				local, err = filepath.EvalSymlinks(local)
				if err == nil {
					if e := p.CheckTarget(local); e != nil {
						problems = append(problems, path+": "+e.Error())
						continue
					}
					info, err = os.Lstat(local)
				}
				if err != nil {
					problems = append(problems, path+"\nCannot read the link target. Check the link and its permissions.")
					continue
				}
			}
		}
		if !known[key] || info == nil || (!info.Mode().IsRegular() && !info.IsDir()) {
			if explicit[key] {
				problems = append(problems, path+": Need both a local file and a shared version in "+store+". Check with\n"+hints.Status(path))
			}
			continue
		}
		if shared == "" {
			shared, err = p.Storage.SnapshotPath(store, key, false)
		}
		if err != nil {
			problems = append(problems, path+": "+err.Error())
			continue
		}
		if info.IsDir() {
			comparison, e := directoryDiff(p.Paths, work, local, link, shared)
			if e != nil {
				return 2, e
			}
			if opts.JSON {
				return 0, execution.WriteJSON(comparison)
			}
			compared++
			if comparison.Summary != "" {
				output.Heading(path + "/")
				output.Say(comparison.Summary)
				changed++
			}
			continue
		}
		if opts.JSON {
			return 2, errors.New("Use show --shared --json for files.")
		}
		different, err := compare(path, shared, local)
		if err != nil {
			problems = append(problems, path+": "+err.Error())
			continue
		}
		compared++
		if different {
			changed++
		}
	}
	if opts.JSON {
		return 2, errors.New("Choose a local directory with an independent shared version.")
	}
	if len(problems) > 0 {
		output.Failures("Could not compare", problems)
		return 2, nil
	}
	if compared == 0 {
		output.Say("No local files to compare with " + store + ".")
		output.Hint("Check available files with\nstowaway status")
	} else if changed == 0 {
		output.Say("No differences from " + store + ".")
	}
	return 0, nil
}

func compare(path, shared, local string) (bool, error) {
	// Pass only verified, already-open regular files to diff. Opening the
	// original paths again could follow a replacement symlink to another file.
	left, sharedInfo, err := filesystem.OpenRegular(shared)
	if err != nil {
		return false, err
	}
	defer left.Close()
	right, localInfo, err := filesystem.OpenRegular(local)
	if err != nil {
		return false, err
	}
	defer right.Close()
	label := output.Arg(path)
	cmd := exec.Command("diff", "-u", "-L", "shared/"+label, "-L", "local/"+label, "/dev/fd/3", "/dev/fd/4")
	cmd.ExtraFiles = []*os.File{left, right}
	data, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return false, fmt.Errorf("could not run system diff: %w", err)
	}
	before, after := sharedInfo.Mode().Perm(), localInfo.Mode().Perm()
	if before != after {
		output.UnifiedDiff(fmt.Sprintf("~ %s · Mode %04o → %04o\n", label, before, after))
	}
	if err == nil {
		return before != after, nil
	}
	output.UnifiedDiff(string(data))
	return true, nil
}

type directoryComparison struct {
	SchemaVersion     int    `json:"schemaVersion"`
	Summary           string `json:"summary"`
	Version           string `json:"version"`
	SharedHasSymlinks bool   `json:"sharedHasSymlinks"`
	Target            string `json:"target,omitempty"`
}

func directoryDiff(policy filesystem.PathPolicy, work, local, link, shared string) (*directoryComparison, error) {
	diff, err := inspection.CompareTrees(policy, shared, local)
	if err != nil {
		return nil, err
	}
	sharedVersion, err := policy.TreeVersion(shared, true)
	if err != nil {
		return nil, err
	}
	localVersion, err := policy.TreeVersion(local, true)
	if err != nil {
		return nil, err
	}
	if sharedVersion != diff.BeforeVersion || localVersion != diff.AfterVersion {
		return nil, execution.ErrStale
	}
	return &directoryComparison{
		SchemaVersion: 1, Summary: diff.Summary, Target: link, SharedHasSymlinks: diff.BeforeHasSymlinks,
		Version: execution.DirectoryVersion(work, local, link, shared, localVersion, sharedVersion),
	}, nil
}
