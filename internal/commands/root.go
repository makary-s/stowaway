package commands

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/diff"
	"stowaway/internal/commands/drop"
	"stowaway/internal/commands/hook"
	"stowaway/internal/commands/integrations"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/commands/link"
	"stowaway/internal/commands/plugin"
	"stowaway/internal/commands/status"
	"stowaway/internal/commands/storage"
	"stowaway/internal/project"
	"stowaway/internal/worktree"
)

func Run(script, version string) int {
	if len(os.Args) >= 2 && os.Args[1] == "worktree-hook" {
		if err := integrations.Restore(os.Args[2:]); err != nil {
			output.Warn("stowaway: " + err.Error())
		}
		return 0
	}
	// Managed Bash blocks invoke this private protocol on the prompt path.
	// Keep it independent of the public integration management commands.
	if len(os.Args) == 3 && os.Args[1] == "shell-hook" && os.Args[2] == "--check" {
		if err := hook.Check(); err != nil {
			output.Fail("stowaway: " + err.Error())
			return 2
		}
		return 0
	}
	code := 0
	stores := storage.New(&code)
	stores.Args = checkCommand
	plugins := plugin.New(&code)
	plugins.Args = checkCommand
	integrationsCmd := integrations.New(&code, script)
	integrationsCmd.Args = checkCommand
	sections := []section{
		{"Files", []*cobra.Command{integrations.NewInit(&code, script), drop.New(&code)}},
		{"Inspect", []*cobra.Command{status.New(&code), diff.New(&code), link.NewShow(&code)}},
		{"More", []*cobra.Command{stores, plugins, integrationsCmd, configCommand()}},
	}
	var root *cobra.Command
	handle := func(args []string, opts execution.Options) (int, error) {
		if err := link.Validate(args, opts); err != nil {
			return 2, execution.Problem{Code: "invalid_arguments", Message: err.Error()}
		}
		plainRestore := len(args) == 0 && !opts.Prune && !opts.Force && opts.Storage == "" && !opts.JSON
		p, err := worktree.Load(true, worktree.Mutation(opts.DryRun))
		if plainRestore && errors.Is(err, project.ErrOutside) {
			return 0, root.Help()
		}
		if err != nil {
			return 2, err
		}
		result, err := link.Run(p, args, opts, plainRestore)
		if !plainRestore || err != nil || opts.DryRun || result > 1 {
			return result, err
		}
		issues, err := status.Remaining(p)
		return max(result, issues), err
	}
	root = execution.Command(&code, "stowaway [path...]", "Share ignored files across working copies", cobra.ArbitraryArgs, execution.Mutation(handle))
	root.Args = checkPaths
	link.AddFlags(root)
	root.Version = version
	root.SetVersionTemplate("{{.Name}} {{.Version}}\n")
	root.SilenceUsage, root.SilenceErrors = true, true
	root.CompletionOptions.DisableDefaultCmd = true
	for _, s := range sections {
		root.AddCommand(s.commands...)
	}
	root.SetHelpFunc(func(c *cobra.Command, _ []string) {
		if c == root {
			overview(root, sections)
		} else {
			commandHelp(c)
		}
	})
	root.SetHelpCommand(&cobra.Command{
		Use:   "help [command]",
		Short: "Show help for a command",
		RunE: func(_ *cobra.Command, args []string) error {
			c, rest, err := root.Find(args)
			if err != nil {
				return err
			}
			if err := checkCommand(c, rest); err != nil {
				return err
			}
			return c.Help()
		},
	})
	root.SetFlagErrorFunc(execution.UsageError)
	if cmd, err := root.ExecuteC(); err != nil {
		if cmd != nil && cmd.Flags().Lookup("json") != nil && wantsJSON(os.Args[1:]) {
			problem := execution.ProblemFor(err)
			if code == 0 {
				problem.Code = "invalid_arguments"
				code = 2
			}
			if execution.WriteJSON(map[string]any{"schemaVersion": 1, "error": problem}) != nil {
				return 2
			}
			return code
		}
		summary, details, _ := strings.Cut(err.Error(), "\n")
		output.Fail("stowaway: " + summary)
		if details != "" {
			output.Problem(details)
		}
		if code == 0 {
			return 2
		}
	}
	return code
}

// Flag parsing can fail before Cobra reaches --json.
func wantsJSON(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" {
			return true
		}
	}
	return false
}

// Only the first argument can name a command. Never guess from files on disk:
// a typo must not publish an ignored file with the same name.
func checkPaths(cmd *cobra.Command, args []string) error {
	if len(args) > 0 && args[0] == "" {
		return errors.New("Expected a file path.")
	}
	if cmd.ArgsLenAtDash() == 0 {
		if len(args) == 0 {
			return errors.New("Choose at least one path after --.")
		}
		return nil
	}
	if len(args) == 0 || execution.ExplicitPath(args[0]) {
		return nil
	}
	return fmt.Errorf("%w\nTo share a file with that name, run\nstowaway %s", checkCommand(cmd, args), hints.PathArg(args[0]))
}

// Cobra leaves unmatched names as arguments when the parent is itself runnable.
func checkCommand(parent *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	parent.SuggestionsMinimumDistance = 2
	path := parent.CommandPath()
	suggestion := "For available commands, run\n" + path + " --help"
	if names := parent.SuggestionsFor(args[0]); len(names) > 0 {
		suggestion = "Did you mean\n" + path + " " + strings.Join(names, " --help\n"+path+" ") + " --help"
	}
	return fmt.Errorf("unknown command %q\n  %s", args[0], suggestion)
}
