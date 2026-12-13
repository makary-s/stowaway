package link

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

type change struct {
	plan
	previous   os.FileInfo
	actionName string
}

func prepare(p *worktree.Tree, key, store string, opts execution.Options) (change, error) {
	path := output.ScopedPath(p.Scope, key)
	arg := output.Arg(path)
	if opts.Storage != "" {
		arg = "-s " + output.Arg(opts.Storage) + " " + arg
	}
	if owner, err := p.BrokenStore(key); err != nil {
		return change{}, err
	} else if owner != "" {
		if opts.Storage != "" && owner != store {
			return change{}, fmt.Errorf("Broken link belongs to %s. Check it with\n%s", owner, hints.Status(path))
		}
		if !opts.Prune {
			return change{}, fmt.Errorf("The shared file is gone. To remove the broken link, run\nstowaway link --prune %s", arg)
		}
		work := filepath.Join(p.Root, key)
		target, err := os.Readlink(work)
		return change{plan: plan{key: key, work: work, link: target}, actionName: "prune"}, err
	}
	a, err := inspect(p, store, key)
	switch {
	case errors.Is(err, errNotIgnored):
		rules := "the configured ignore rules"
		if len(p.IgnoreFiles) > 0 {
			rules = strings.Join(p.IgnoreFiles, " or ")
		}
		return change{}, fmt.Errorf("Only ignored files can be shared. Add a matching rule for %s to %s, then run\nstowaway link %s", path, rules, arg)
	case errors.Is(err, errMissingFile):
		return change{}, fmt.Errorf("No local or shared file found. Check the path and store with\n%s", hints.Status(path))
	case err != nil:
		return change{}, err
	}
	c := change{plan: a, actionName: a.action}
	if a.link != "" && opts.Mode == "" {
		message := fmt.Sprintf("External link to %s kept. To import its contents and redirect this link, preview with\nstowaway link --use-local --dry-run %s", a.link, arg)
		if a.action != "create" {
			message += "\nTo redirect this link to the shared version instead, preview with\nstowaway link --use-shared --dry-run " + arg
		}
		return change{}, errors.New(message + "\nThe external target stays in place.")
	}
	if a.action == "overwrite" && opts.Mode == "" {
		return change{}, errors.New(hints.Conflict(path, opts.Storage))
	}
	if opts.Mode == "use-shared" && a.action == "create" {
		return change{}, errors.New("No shared version exists. Omit --use-shared to share the local file.")
	}
	if opts.Mode == "use-local" && a.action == "restore" {
		return change{}, errors.New("No local version exists. Omit --use-local to restore the shared file.")
	}
	if opts.Mode == "use-shared" && (a.action == "overwrite" || a.link != "") {
		c.actionName = "replace"
		c.previous, err = os.Lstat(a.work)
	}
	return c, err
}

func (c change) applyTo(p *worktree.Tree, store string, replaced map[string]bool) error {
	switch c.actionName {
	case "prune":
		owner, err := p.BrokenStore(c.key)
		if err != nil {
			return err
		}
		if owner == "" || !filesystem.PointsTo(c.work, c.link) {
			return errors.New("Link changed. Check it with stowaway status.")
		}
		return filesystem.Unlink(c.work, c.link)
	case "replace":
		current, err := inspect(p, store, c.key)
		if err != nil {
			return err
		}
		if current != c.plan {
			return errors.New("File changed before replacement. Inspect it with stowaway status.")
		}
		if err := filesystem.RequireFile(c.snap); err != nil {
			return err
		}
		return filesystem.InstallLink(c.work, c.snap, func(path string) bool {
			old, err := os.Lstat(path)
			return err == nil && os.SameFile(old, c.previous) && old.Mode() == c.previous.Mode() && old.Size() == c.previous.Size() && old.ModTime().Equal(c.previous.ModTime())
		})
	default:
		return c.apply(p, store, replaced)
	}
}

// Validate the complete explicit selection, including external link chains,
// before publishing any file. Automatic restoration handles paths independently.
func selected(p *worktree.Tree, keys []string, store string, opts execution.Options, problems []string, stop func() bool) (int, error) {
	plans := map[string]change{}
	replaced := map[string]bool{}
	for _, key := range keys {
		if stop() {
			return 2, errors.New("Interrupted before linking files.")
		}
		c, err := prepare(p, key, store, opts)
		if err != nil {
			problems = append(problems, output.ScopedPath(p.Scope, key)+": "+err.Error())
			continue
		}
		plans[key] = c
		if c.actionName != "linked" {
			replaced[c.work] = true
		}
		if c.actionName == "overwrite" {
			replaced[c.snap] = true
		}
	}
	for _, key := range keys {
		c, ok := plans[key]
		if !ok || c.actionName == "prune" || c.actionName == "replace" {
			continue
		}
		if err := c.checkChain(replaced); err != nil {
			problems = append(problems, output.ScopedPath(p.Scope, key)+": "+err.Error())
		}
	}
	if len(problems) > 0 {
		output.Failures("Nothing linked", problems)
		return 2, nil
	}
	code, err := batch.Run(p.Scope, "link", keys, true, stop, func(key string) (string, error) {
		c := plans[key]
		if !opts.DryRun {
			if err := c.applyTo(p, store, replaced); err != nil {
				return "", err
			}
		}
		return c.actionName, nil
	}, describe(store, opts), nil)
	if code == 0 && !opts.DryRun && !stop() {
		for _, c := range plans {
			if c.actionName == "create" || c.actionName == "overwrite" {
				target := store
				if store == p.Storage.DefaultStore() {
					target = ""
				}
				output.Hint(hints.Link("To connect files in another working copy, run", target))
				break
			}
		}
	}
	return code, err
}
