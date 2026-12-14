package commands

import (
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/project"
)

type section struct {
	title    string
	commands []*cobra.Command
}

func overview(root *cobra.Command, sections []section) {
	output.Heading(root.Name() + " · " + root.Short)
	output.Prose("Edits appear in every linked working copy.")
	output.Rows("Get started", []output.Row{
		{Name: output.Code("stowaway --auto --dry-run"), Description: "See which files Stowaway can share automatically"},
		{Name: output.Code("stowaway --auto"), Description: "Share matching files and restore missing links"},
		{Name: output.Code("stowaway .env"), Description: "Share one ignored file"},
		{Name: output.Code("stowaway"), Description: "Restore missing links and report issues"},
	})
	output.Say("")
	output.Prose("Automatic sharing can include secrets and entire folders.")
	output.Prose("Quote globs. For a name like status, run stowaway ./status or stowaway -- status.")
	for _, s := range sections {
		commandList(s.title, s.commands)
	}
	commandFlags(root)
	output.Say("")
	output.Prose("Run " + output.Code("stowaway") + " " + output.Argument("<command>") + " " + output.Flag("--help") + " for examples and options.")
	output.Prose("Check the installed version with " + output.Code("stowaway --version") + ".")
}

func configCommand() *cobra.Command {
	var printDefaults, printPath bool
	c := &cobra.Command{
		Use:   "config",
		Short: "Find the config file and see available settings",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if printPath {
				path, err := project.ConfigPath()
				if err != nil {
					return err
				}
				_, err = io.WriteString(c.OutOrStdout(), path+"\n")
				return err
			}
			if !printDefaults {
				return c.Help()
			}
			_, err := io.WriteString(c.OutOrStdout(), project.DefaultYAML())
			return err
		},
	}
	c.Flags().BoolVar(&printDefaults, "print-defaults", false, "Print the default config as YAML")
	c.Flags().BoolVar(&printPath, "path", false, "Print the absolute config path")
	c.MarkFlagsMutuallyExclusive("path", "print-defaults")
	c.SetHelpFunc(func(_ *cobra.Command, _ []string) {
		if path, err := project.ConfigPath(); err == nil {
			output.Field("Config", output.ShortPath(path))
		}
		output.Prose("The first run of stowaway in a project creates this file if missing.")
		output.Prose("Set default_links to a list of project-relative patterns for stowaway --auto. End a pattern with / for whole directories.")
		output.Rows("Try it", []output.Row{
			{Name: "stowaway config --print-defaults", Description: "Print the default config as YAML"},
			{Name: "stowaway --auto --dry-run", Description: "Preview matching files and missing links"},
		})
		output.Rows("Other settings", []output.Row{
			{Name: "storage.directory", Description: "Absolute path to the stores, outside working copies"},
			{Name: "plugins", Description: "Enabled plugins in lookup order, e.g. [workspace]"},
			{Name: "enableBuiltinPlugins", Description: "Set to false to disable built-in Git support"},
			{Name: "ignore.files", Description: "Ignore filenames for Git, e.g. [.gitignore]"},
			{Name: "ignore.command", Description: "Command and arguments to print rules instead of ignore.files"},
		})
	})
	return c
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
	commandFlags(c)
	if safety != "" {
		output.Say("")
		output.Heading("Safety")
		output.Indented(safety)
	}
}

func commandFlags(c *cobra.Command) {
	var options, conflicts []output.Row
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" || f.Name == "version" {
			return
		}
		name := "--" + f.Name
		if f.Shorthand != "" {
			name = "-" + f.Shorthand + ", " + name
		}
		name = output.Flag(name)
		if f.Name == "storage" {
			name += " " + output.Argument("<name>")
		} else if f.Name == "expect" {
			name += " " + output.Argument("<version>")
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
}
