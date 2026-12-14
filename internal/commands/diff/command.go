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
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "diff [file...]", "Compare local and shared versions", cobra.ArbitraryArgs, run)
	execution.StorageFlag(c)
	c.Long = `Show differences from the shared file to your local file. Without paths, compare all local copies under this directory.

External links are followed to regular files. The output may show secrets. Nothing is changed.`
	c.Example = `stowaway diff .env
stowaway diff 'services/*/.env'
stowaway diff`
	return c
}

func run(args []string, opts execution.Options) (int, error) {
	p, err := worktree.Load(false)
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
	keys, explicit, err := inspection.Select(p, args, known, false)
	if err != nil {
		return 2, err
	}
	compared, changed := 0, 0
	var problems []string
	for _, key := range keys {
		path := output.ScopedPath(p.Scope, key)
		local, info, err := p.Inspect(key)
		if err != nil {
			problems = append(problems, path+": "+err.Error())
			continue
		}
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
				local, err = filepath.EvalSymlinks(local)
				if err == nil {
					info, err = os.Lstat(local)
				}
				if err != nil {
					problems = append(problems, path+"\nCannot read the link target. Check the link and its permissions.")
					continue
				}
			}
		}
		if !known[key] || info == nil || !info.Mode().IsRegular() {
			if explicit[key] {
				problems = append(problems, path+": Need both a local file and a shared version in "+store+". Check with\n"+hints.Status(path))
			}
			continue
		}
		shared, err := p.Storage.SnapshotPath(store, key, false)
		if err != nil {
			problems = append(problems, path+": "+err.Error())
			continue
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
	left, _, err := filesystem.OpenRegular(shared)
	if err != nil {
		return false, err
	}
	defer left.Close()
	right, _, err := filesystem.OpenRegular(local)
	if err != nil {
		return false, err
	}
	defer right.Close()
	label := output.Arg(path)
	cmd := exec.Command("diff", "-u", "-L", "shared/"+label, "-L", "local/"+label, "/dev/fd/3", "/dev/fd/4")
	cmd.ExtraFiles = []*os.File{left, right}
	data, err := cmd.Output()
	if err == nil {
		return false, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return false, fmt.Errorf("could not run system diff: %w", err)
	}
	output.UnifiedDiff(string(data))
	return true, nil
}
