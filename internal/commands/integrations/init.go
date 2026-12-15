package integrations

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/commands/link"
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

// Prompts and installers can outlive the configuration we checked. Apply
// current rules, but never silently switch projects or storage.
func loadInitTree(previous *worktree.Tree, access worktree.Access) (*worktree.Tree, error) {
	tree, err := worktree.Load(true, access)
	if err != nil {
		return nil, err
	}
	if previous != nil && (tree.PluginName() != previous.PluginName() || !previous.SameRepository(tree.Config) ||
		tree.Root != previous.Root || tree.Scope != previous.Scope || tree.Directory != previous.Directory) {
		return nil, errors.New("Project or storage changed during setup. Run stowaway init again.")
	}
	return tree, selection.ValidatePatterns(tree.DefaultLinks)
}

func NewInit(code *int, script string) *cobra.Command {
	run := func(_ []string, opts execution.Options) (int, error) {
		tree, err := loadInitTree(nil, worktree.Mutation(opts.DryRun))
		if err != nil {
			return 2, err
		}
		// Reject mixed stores before the first question. The file operation
		// checks the selection again under the writer lock.
		if _, err = batch.Store(tree, "", true); err != nil {
			return 2, err
		}

		interactive := !opts.JSON && output.CanPrompt()
		result, changed := 0, false
		if interactive || opts.Yes {
			result, changed = setup(script, tree, opts, interactive)
			if result == 130 {
				return result, nil
			}
			if !opts.DryRun {
				tree, err = loadInitTree(tree, worktree.Change)
			}
		}
		files := 2
		if err == nil {
			opts.Discover = true
			files, err = link.Run(tree, nil, opts, false)
		}
		if changed && files == 2 {
			return 1, err
		}
		return max(result, files), err
	}
	c := execution.Command(code, "init", "Set up integrations and share matching files", cobra.NoArgs, execution.Mutation(run))
	c.Long = "Offer available integrations, restore missing links and share new ignored paths matching default_links under this directory. Answers are remembered. Without a terminal or with --json, integrations are skipped unless you use --yes.\n\nPatterns can share secrets and entire folders. Preview with stowaway init --dry-run. Worktree hooks restore shared files across the entire new working copy. Enable them only for trusted projects."
	c.Example = "stowaway init --dry-run\nstowaway init\nstowaway init --yes --json"
	c.Flags().Bool("yes", false, "Accept new plugin worktree hooks only, including user-wide hooks. Excludes Bash and VS Code")
	c.Flags().Bool("dry-run", false, "Preview without prompting, installing or saving answers")
	execution.JSONFlag(c)
	return c
}

func setup(script string, tree *worktree.Tree, opts execution.Options, interactive bool) (int, bool) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	reader := bufio.NewReader(os.Stdin)
	result, changed := 0, false
	record := func(name, outcome string, err error) {
		if err != nil {
			result = 1
			outcome = "failed"
		} else if outcome == "installed" || outcome == "declined" {
			changed = true
		}
		if opts.JSON {
			opts.Report.Integrations = append(opts.Report.Integrations, execution.IntegrationResult{Name: name, Result: outcome, Error: execution.ProblemFor(err)})
		} else if err != nil {
			output.Warn(name + ": " + err.Error())
		} else if outcome == "planned" {
			output.Detail("Would install " + name)
		} else if outcome == "available" {
			output.Detail("Would ask about " + name)
		}
	}

	items, err := catalog(ctx, script)
	if err != nil {
		record("integrations", "", err)
	}
	// Stable sort preserves resolver order for other plugins, then Bash and VS Code.
	priority := func(item integration) int {
		if item.name == tree.PluginName()+".worktree" {
			return 0
		}
		if item.worktree() {
			return 1
		}
		return 2
	}
	slices.SortStableFunc(items, func(a, b integration) int { return priority(a) - priority(b) })
	// A user can disable a plugin in another terminal while answering.
	// Refresh the remaining drivers after each interactive decision.
	refresh := false
	for _, item := range items {
		if ctx.Err() != nil {
			return 130, changed
		}
		automatic := opts.Yes && item.worktree()
		if !interactive && !automatic {
			continue
		}
		name := item.name
		if item.worktree() && !launcherAvailable(tree, name) {
			continue
		}
		if refresh && item.worktree() {
			item, err = lookup(ctx, script, name)
			if err != nil {
				record(name, "", err)
				continue
			}
		}
		kind, _, err := item.status()
		if err != nil {
			record(name, "", err)
			continue
		}
		if kind == updateAvailable && interactive {
			output.Hint("Update with\nstowaway integrations install " + name)
		}
		if kind != available {
			continue
		}
		done, err := answered(name, opts.DryRun)
		if err != nil {
			record(name, "", err)
			continue
		}
		if done {
			continue
		}
		if opts.DryRun {
			if automatic {
				record(name, "planned", nil)
			} else {
				record(name, "available", nil)
			}
			continue
		}
		if ctx.Err() != nil {
			return 130, changed
		}
		if !automatic {
			yes, ok := prompt(ctx, reader, item)
			refresh = true
			if !ok || ctx.Err() != nil {
				return 130, changed
			}
			if !yes {
				record(name, "declined", remember(name))
				continue
			}
		}
		record(name, "installed", changeIntegration(ctx, script, name, true, opts.JSON))
	}
	if ctx.Err() != nil {
		return 130, changed
	}
	return result, changed
}

// Apply the same restrictions as the worktree launcher before offering it.
func launcherAvailable(tree *worktree.Tree, name string) bool {
	if name == "git.worktree" && tree.PluginName() == "git" && len(tree.IgnoreFiles) == 0 {
		// Git ignore.command is never executed on checkout.
		return false
	}
	if _, err := exec.LookPath("stowaway"); err != nil {
		return false
	}
	for _, dir := range strings.Split(os.Getenv("PATH"), string(os.PathListSeparator)) {
		if !filepath.IsAbs(dir) || dir == tree.Root || strings.HasPrefix(dir, tree.Root+"/") {
			return false
		}
	}
	return true
}

func prompt(ctx context.Context, reader *bufio.Reader, item integration) (bool, bool) {
	var question string
	switch item.name {
	case "bash":
		question = "Enable missing-file reminders in ~/.bashrc?"
	case "vscode":
		question = "Install the Stowaway extension in VS Code for this user?"
	default:
		scope := "all new worktrees for this user"
		if item.name == "git.worktree" {
			scope = "new worktrees of this repository"
		}
		question = fmt.Sprintf("Enable %s to restore shared files, including secrets, in %s?", item.name, scope)
	}
	output.Prose(question)
	for {
		fmt.Fprint(os.Stdout, "[y/N] ")
		line := make(chan string, 1)
		go func() {
			defer close(line)
			if s, err := reader.ReadString('\n'); err == nil {
				line <- s
			}
		}()
		select {
		case <-ctx.Done():
			return false, false
		case s, ok := <-line:
			if !ok {
				return false, false
			}
			switch strings.ToLower(strings.TrimSpace(s)) {
			case "yes", "y":
				return true, true
			case "no", "n", "":
				return false, true
			default:
				output.Say("Please answer yes or no.")
			}
		}
	}
}
