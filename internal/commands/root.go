package commands

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/diff"
	"stowaway/internal/commands/hook"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/commands/link"
	"stowaway/internal/commands/plugin"
	"stowaway/internal/commands/status"
	"stowaway/internal/commands/storage"
	"stowaway/internal/commands/unlink"
	"stowaway/internal/project"
	"stowaway/internal/worktree"
)

func Run(script, version string) int {
	code := 0
	stores := storage.New(&code)
	stores.Args = checkCommand
	plugins := plugin.New(&code)
	plugins.Args = checkCommand
	sections := []section{
		{"Files", []*cobra.Command{link.New(&code), unlink.New(&code)}},
		{"Inspect", []*cobra.Command{status.New(&code), diff.New(&code)}},
		{"More", []*cobra.Command{stores, plugins, configCommand(), hook.New(&code, script)}},
	}
	var root *cobra.Command
	root = execution.Command(&code, "stowaway", "Share ignored files on this machine", checkCommand, func(_ []string, opts execution.Options) (int, error) {
		p, err := worktree.Load(true)
		if errors.Is(err, project.ErrOutside) {
			return 0, root.Help()
		}
		if err != nil {
			return 2, err
		}
		result, err := link.Run(p, nil, opts, true)
		if err != nil || opts.DryRun || result > 1 {
			return result, err
		}
		issues, err := status.Remaining(p)
		return max(result, issues), err
	})
	link.DefaultFlags(root)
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
		Use:     "help [command]",
		Short:   "Show help for a command",
		Example: "stowaway help link",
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
	if err := root.Execute(); err != nil {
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
