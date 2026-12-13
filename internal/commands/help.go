package commands

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
)

type section struct {
	title    string
	commands []*cobra.Command
}

func overview(root *cobra.Command, sections []section) {
	output.Heading(root.Name() + " · " + root.Short)
	output.Prose("Edits appear in every linked working copy.")
	output.Say("")
	output.Prose("Try " + output.Code("stowaway link .env") + " here, then " + output.Code("stowaway link") + " in another copy.")
	for _, s := range sections {
		commandList(s.title, s.commands)
	}
	output.Say("")
	output.Prose("Run " + output.Code("stowaway") + " " + output.Argument("<command>") + " " + output.Flag("--help") + " for examples and options.")
}

func commandList(title string, commands []*cobra.Command) {
	var rows []output.Row
	for _, c := range commands {
		if !c.IsAvailableCommand() {
			continue
		}
		name := output.Code(c.Name())
		if _, args, ok := strings.Cut(c.Use, " "); ok {
			name += " " + output.Argument(args)
		}
		rows = append(rows, output.Row{Name: name, Description: c.Short})
	}
	output.Rows(title, rows)
}

func commandHelp(c *cobra.Command) {
	intro, safety, _ := strings.Cut(c.Long, "\n\n")
	if intro == "" {
		intro = c.Short
	}
	output.Prose(intro)
	output.Say("")
	output.Heading("Usage")
	output.Prose("  " + output.Code(execution.Usage(c)))
	if c.HasAvailableSubCommands() {
		commandList("Commands", c.Commands())
	}
	if c.Example != "" {
		output.Say("")
		output.Heading("Examples")
		var rows []output.Example
		for _, line := range strings.Split(c.Example, "\n") {
			args := strings.TrimSpace(strings.TrimPrefix(line, c.CommandPath()))
			rows = append(rows, output.Example{Command: c.CommandPath(), Argument: args})
		}
		output.Examples(rows...)
	}
	var options, conflicts []output.Row
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		name := "--" + f.Name
		if f.Shorthand != "" {
			name = "-" + f.Shorthand + ", " + name
		}
		name = output.Flag(name)
		if f.Name == "storage" {
			name += " " + output.Argument("<name>")
		} else if f.Name == "type" {
			name += " " + output.Argument("<type>")
		}
		row := output.Row{Name: name, Description: f.Usage}
		if f.Name == "use-local" || f.Name == "use-shared" {
			conflicts = append(conflicts, row)
		} else {
			options = append(options, row)
		}
	})
	output.Rows("Conflicts", conflicts)
	output.Rows("Options", options)
	if safety != "" {
		output.Say("")
		output.Heading("Safety")
		output.Indented(safety)
	}
}
