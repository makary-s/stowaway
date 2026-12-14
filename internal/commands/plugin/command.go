package plugin

import (
	"fmt"

	"github.com/spf13/cobra"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/project"
)

func New(code *int) *cobra.Command {
	group := execution.Command(code, "plugin", "List and manage project plugins", cobra.NoArgs, list)
	group.Long = "Enabled plugins run in the listed order. Built-in Git runs last. Only install plugins you trust."
	group.Example = "stowaway plugin\nstowaway plugin add ./my-plugin"
	add := execution.Command(code, "add <directory>", "Install or update a local plugin", cobra.ExactArgs(1), change("add", "Installed"))
	add.Long = "Copy a directory containing plugin.yaml and enable it. Updating preserves the current state and priority.\n\nPlugins can run commands when Stowaway checks a project. Only install trusted code."
	add.Example = "stowaway plugin add ./my-plugin\nstowaway plugin add ./my-plugin --disabled"
	add.Flags().Bool("disabled", false, "Leave a new plugin disabled")
	group.AddCommand(add,
		execution.Command(code, "remove <name>", "Remove the installed copy and its config entry", cobra.ExactArgs(1), change("remove", "Removed")),
		execution.Command(code, "enable <name>", "Enable a plugin before built-in Git", cobra.ExactArgs(1), change("enable", "Enabled")),
		execution.Command(code, "disable <name>", "Keep a plugin installed without running it", cobra.ExactArgs(1), change("disable", "Disabled")))
	return group
}

func list(_ []string, _ execution.Options) (int, error) {
	plugins, err := project.Plugins()
	if err != nil {
		return 2, err
	}
	var rows []output.Row
	for _, p := range plugins {
		state, marker := "Disabled", output.NeutralMarker
		if p.Enabled {
			state, marker = "Enabled", output.SuccessMarker
		}
		if p.Missing {
			state, marker = "Missing · reinstall or disable this plugin", output.IssueMarker
		}
		if p.Builtin {
			state += " · Built-in"
		}
		rows = append(rows, output.Row{Name: marker.Symbol() + " " + p.Name, Description: state})
	}
	output.Rows(fmt.Sprintf("Plugins %d", len(rows)), rows)
	return 0, nil
}

func change(action, verb string) execution.Handler {
	return func(args []string, opts execution.Options) (int, error) {
		p, existing, err := project.ChangePlugin(action, args[0], opts.Mode == "disabled")
		if err != nil {
			return 2, err
		}
		title := verb + " plugin " + p.Name
		if action == "add" {
			if existing {
				title = "Updated plugin " + p.Name
			}
			if p.Enabled {
				title += " · Enabled"
			} else {
				title += " · Disabled"
			}
		}
		output.Result(title, output.SuccessMarker)
		if action == "add" {
			output.Field("Source", output.ShortPath(args[0]))
			output.Field("Path", output.ShortPath(p.Path))
			if !p.Enabled {
				output.Hint("Enable with\nstowaway plugin enable " + p.Name)
			}
		}
		return 0, nil
	}
}
