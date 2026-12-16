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
	"stowaway/internal/commands/internal/inspection"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

type change struct {
	plan
	previous   os.FileInfo
	actionName string
	expected   string
}

func prepare(p *worktree.Tree, key, store string, opts execution.Options) (change, error) {
	if err := p.Paths.Check(key); err != nil {
		return change{}, err
	}
	path := output.ScopedPath(p.Scope, key)
	arg := hints.PathArg(path)
	if opts.Storage != "" {
		arg = "-s " + output.Arg(opts.Storage) + " " + arg
	}
	if parent, e := p.Storage.DirectoryOwner(key); e != nil {
		return change{}, e
	} else if parent != "" && !opts.Prune {
		if opts.Expect != "" {
			return change{}, execution.ErrStale
		}
		owner, e := p.LinkedStore(parent)
		if e != nil {
			return change{}, e
		}
		if owner == store {
			return change{actionName: "covered", plan: plan{key: key}}, nil
		}
		return change{}, fmt.Errorf("Part of shared directory %s/. Link that directory instead.", parent)
	}
	if owner, err := p.BrokenStore(key); err != nil {
		return change{}, err
	} else if owner != "" {
		if opts.Storage != "" && owner != store {
			return change{}, fmt.Errorf("Broken link belongs to %s. Check it with\n%s", owner, hints.Status(path))
		}
		if !opts.Prune {
			return change{}, errors.New(hints.Broken(path, opts.Storage))
		}
		if want := opts.Kinds[key]; want != selection.Any {
			kind, err := p.BrokenKind(owner, key)
			if err != nil {
				return change{}, err
			}
			if kind == 0 {
				if want == 0 {
					return change{actionName: "unknown-kind"}, nil
				}
				return change{}, errors.New("Unknown link type. Prune this exact path without a trailing /.")
			}
			if want == selection.Directory && kind != want {
				return change{}, errors.New("Expected a directory. Remove the trailing / to prune a file.")
			}
			if want == selection.File && kind != want {
				return change{}, errors.New("Expected a file. Use a trailing / to prune a directory.")
			}
		}
		if err := p.CheckFileUntracked(key); err != nil {
			return change{}, err
		}
		work := filepath.Join(p.Root, key)
		target, err := os.Readlink(work)
		return change{plan: plan{key: key, work: work, link: target}, actionName: "prune"}, err
	}
	if opts.Prune {
		return change{}, errors.New("Not a broken Stowaway link. Check stowaway status.")
	}
	a, err := inspect(p, store, key, opts)
	if err != nil {
		err = mergeHint(p, key, store, opts, err)
	}
	switch {
	case errors.Is(err, errExternal):
		return change{}, fmt.Errorf("%w. To redirect it, add --replace-symlinks to --use-shared or --use-local. Preview with --dry-run.", errExternal)
	case errors.Is(err, errNotIgnored):
		rules := "the configured ignore rules"
		if len(p.IgnoreFiles) > 0 {
			rules = strings.Join(p.IgnoreFiles, " or ")
		}
		return change{}, execution.Problem{Code: "not_ignored", Message: fmt.Sprintf("This path is not ignored. Use --force once for an untracked path or add a matching rule for %s to %s, then run\nstowaway %s", path, rules, arg)}
	case errors.Is(err, errMissingFile):
		return change{}, fmt.Errorf("No local or shared file found. Check the path and store with\n%s", hints.Status(path))
	case err != nil:
		return change{}, err
	}
	if opts.Kinds[key] == selection.Directory && !a.tree {
		return change{}, errors.New("Expected a directory. Remove the trailing / to link a file.")
	}
	if opts.Kinds[key] == selection.File && a.tree {
		return change{}, errors.New("Expected a file. Use a trailing / to select directories.")
	}
	c := change{plan: a, actionName: a.action, expected: opts.Expect}
	if strings.HasPrefix(opts.Expect, "import:") {
		if opts.Mode != "use-local" || a.action != "create" || a.link == "" {
			return change{}, execution.ErrStale
		}
		c.expected = ""
	} else if opts.Expect == "absent" {
		if a.action != "create" || a.link != "" {
			return change{}, execution.ErrStale
		}
		// Publishing a new snapshot already uses a create-only filesystem operation.
		c.expected = ""
	} else if opts.Expect != "" {
		if a.action != "overwrite" && a.action != "preserve" {
			return change{}, execution.ErrStale
		}
		if a.tree {
			if opts.Expect != execution.DirectoryVersion(a.work, a.source, a.link, a.snap, a.localVersion, a.sharedVersion) {
				return change{}, execution.ErrStale
			}
		} else if err := a.checkVersion(opts.Expect, a.source, a.snap); err != nil {
			return change{}, err
		}
	}
	if a.action == "overwrite" && opts.Mode == "" {
		return change{}, execution.Problem{Code: "conflict", Message: hints.Conflict(path, opts.Storage)}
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
	if c.tree {
		return c.applyTree(p, store, replaced)
	}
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
		current, err := inspect(p, store, c.key, execution.Options{Force: c.ignoreBypassed, ReplaceSymlinks: c.link != ""})
		if err != nil {
			return err
		}
		if current != c.plan {
			return errors.New("File changed before replacement. Inspect it with stowaway status.")
		}
		if err := filesystem.RequireFile(c.snap); err != nil {
			return err
		}
		if err := c.checkVersion(c.expected, c.source, c.snap); err != nil {
			return err
		}
		return filesystem.InstallLink(c.work, c.snap, func(path string) bool {
			source := path
			if c.link != "" {
				source = c.source
			}
			if c.checkVersion(c.expected, source, c.snap) != nil {
				return false
			}
			old, err := os.Lstat(path)
			return err == nil && os.SameFile(old, c.previous) && old.Mode() == c.previous.Mode() && old.Size() == c.previous.Size() && old.ModTime().Equal(c.previous.ModTime())
		})
	default:
		return c.apply(p, store, replaced, c.expected)
	}
}

// An editor may still be showing an older inventory. Recheck each path
// separately and use only the create-new-link operation, even if a local
// version has appeared and happens to match the snapshot.
func restoreOnly(p *worktree.Tree, keys []string, store string, opts execution.Options, stop func() bool) (int, error) {
	return batch.Run(p.Scope, "link", keys, len(keys) == 1, stop, func(key string) (outcome, error) {
		c, err := automatic(p, key, store, opts, "")
		if err != nil {
			return outcome{}, err
		}
		if c.work != "" {
			if c.actionName != "restore" {
				return outcome{}, execution.ErrStale
			}
			if !opts.DryRun {
				if err := c.applyTo(p, store, nil); err != nil {
					return outcome{}, err
				}
			}
		}
		return c.outcome(), nil
	}, describe(p, store, opts), nil, opts)
}

// Validate the complete selection, including external link chains,
// before publishing any file. Automatic restoration handles paths independently.
func selected(p *worktree.Tree, keys []string, store string, opts execution.Options, problems []string, stop func() bool) (int, error) {
	failed := func(key string, err error) {
		path := output.ScopedPath(p.Scope, key)
		if opts.JSON {
			opts.Report.Failure(path, err)
		}
		problems = append(problems, path+"\n"+err.Error())
	}
	plans := map[string]change{}
	replaced := map[string]bool{}
	for _, key := range keys {
		if stop() {
			return 2, errors.New("Interrupted before linking files.")
		}
		c, err := prepare(p, key, store, opts)
		if err != nil {
			failed(key, err)
			continue
		}
		for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
			if plans[parent].tree {
				failed(key, fmt.Errorf("Already selected parent directory %s/. Choose the directory or individual files.", parent))
				break
			}
		}
		plans[key] = c
		if c.work != "" && c.actionName != "linked" {
			replaced[c.work] = true
		}
		if c.actionName == "overwrite" {
			replaced[c.snap] = true
		}
	}
	for _, key := range keys {
		c, ok := plans[key]
		if !ok || c.actionName == "prune" {
			continue
		}
		if err := c.checkChain(replaced); err != nil {
			failed(key, err)
		}
	}
	if len(problems) > 0 {
		if !opts.JSON {
			output.Failures("Nothing linked", problems)
		}
		return 2, nil
	}
	code, err := batch.Run(p.Scope, "link", keys, true, stop, func(key string) (outcome, error) {
		c := plans[key]
		if c.tree && !opts.JSON && (c.actionName == "replace" || c.actionName == "overwrite") {
			before, after := c.source, c.snap
			side := "local"
			if c.actionName == "overwrite" {
				side = "shared"
				before, after = after, before
			}
			path := output.Arg(output.ScopedPath(p.Scope, key) + "/")
			if c.link != "" && c.actionName == "replace" {
				output.Warn("Redirecting the external link at " + path + ". Its target stays in place.")
			} else if opts.DryRun {
				comparison, err := inspection.CompareTrees(p.Paths, before, after)
				if err != nil {
					return outcome{}, err
				}
				output.Heading("Would replace the entire " + side + " directory " + path)
				output.Say(strings.TrimSuffix(comparison.Summary, "\n"))
			} else {
				output.Warn("Replacing the entire " + side + " directory " + path + ". Contents are not merged.")
			}
		}
		if !opts.DryRun && c.work != "" {
			if err := c.applyTo(p, store, replaced); err != nil {
				return outcome{}, err
			}
		}
		return c.outcome(), nil
	}, describe(p, store, opts), nil, opts)
	if code == 0 && !opts.JSON && !opts.DryRun && !stop() {
		for _, c := range plans {
			if !c.ignoreBypassed && (c.actionName == "create" || c.actionName == "overwrite") {
				hintNextCopy(p, store)
				break
			}
		}
	}
	return code, err
}

func hintNextCopy(p *worktree.Tree, store string) {
	if store == p.Storage.DefaultStore() {
		store = ""
	}
	output.Hint(hints.Link("To connect files in another working copy, run", store))
}
