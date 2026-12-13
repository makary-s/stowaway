package commands

import (
	"context"
	"io"
	"os"
	"strings"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"stowaway/internal/commands/add"
	"stowaway/internal/commands/apply"
	"stowaway/internal/commands/attach"
	"stowaway/internal/commands/detach"
	"stowaway/internal/commands/hook"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/commands/prune"
	"stowaway/internal/commands/remove"
	"stowaway/internal/commands/status"
	"stowaway/internal/commands/storage"
	"stowaway/internal/commands/sync"
)

func Run(script string) int {
	root := &cobra.Command{
		Use:   "stowaway",
		Short: "Share ignored files across working copies",
	}
	code := 0
	sections := []struct {
		title    string
		commands []*cobra.Command
	}{
		{"Sharing", []*cobra.Command{add.New(&code), remove.New(&code), sync.New(&code), status.New(&code)}},
		{"Edit without sharing", []*cobra.Command{detach.New(&code), attach.New(&code), apply.New(&code)}},
		{"Storage management", []*cobra.Command{storage.New(&code), prune.New(&code)}},
		{"Shell integration", []*cobra.Command{hook.New(&code, script)}},
	}
	for _, section := range sections {
		root.AddCommand(section.commands...)
	}

	// Fang renders the full help for each command.
	if len(os.Args) == 1 || len(os.Args) == 2 && (os.Args[1] == "--help" || os.Args[1] == "-h" || os.Args[1] == "help") {
		output.Heading(root.Name() + " · " + root.Short)
		output.Say("")
		output.Say("Keep your " + output.Argument(".env") + " files, secrets and local configs in sync")
		output.Say("without committing them or copying them by hand.")
		output.Say("")
		output.Heading("Example")
		output.Examples(
			output.Example{Command: "stowaway add", Argument: ".env", Note: "In your current working copy"},
			output.Example{Command: "stowaway sync", Note: "In another working copy"},
		)
		for _, section := range sections {
			output.Say("")
			output.Heading(section.title)
			names := make([]string, len(section.commands))
			width := 0
			for i, cmd := range section.commands {
				names[i] = output.Code(cmd.Name())
				_, args, _ := strings.Cut(cmd.Use, " ")
				switch cmd.Name() {
				case "add":
					args = "<file>..."
				case "storage":
					args = "[command]"
				case "prune":
					names[i] += " " + output.Flag("--dry-run")
				}
				if args != "" {
					names[i] += " " + output.Argument(args)
				}
				width = max(width, lipgloss.Width(names[i]))
			}
			for i, name := range names {
				output.Say("  " + name + strings.Repeat(" ", width-lipgloss.Width(name)+3) + section.commands[i].Short)
			}
		}
		output.Say("")
		output.Say(output.Bold("Tip") + "  " + output.Code("stowaway") + " " + output.Argument("<command>") + " " + output.Flag("--help") + " for examples and options")
		return 0
	}
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return execution.UsageError(c, err)
	})
	err := fang.Execute(context.Background(), root, fang.WithoutManpage(), fang.WithoutVersion(), fang.WithoutCompletions(),
		fang.WithErrorHandler(func(_ io.Writer, _ fang.Styles, err error) {
			summary, details, _ := strings.Cut(err.Error(), "\n")
			output.Fail("stowaway: " + summary)
			if details != "" {
				output.Problem(details)
			} else if strings.HasPrefix(summary, "unknown command ") {
				output.Problem("  To see available commands, run\nstowaway --help")
			}
		}))
	if err != nil && code == 0 {
		return 2
	}
	return code
}
