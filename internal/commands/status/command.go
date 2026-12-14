package status

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	var types []string
	c := execution.Command(code, "status [file...]", "See what's linked, local or missing", cobra.ArbitraryArgs, func(args []string, opts execution.Options) (int, error) {
		filter := statusFilter{types: map[string]bool{}, issues: opts.Mode == "issues", quiet: opts.Quiet, json: opts.JSON, literal: opts.Literal}
		if opts.JSON && opts.Quiet {
			return 2, fmt.Errorf("choose either --quiet or --json")
		}
		if filter.quiet && !filter.issues {
			return 2, fmt.Errorf("use --quiet with --issues: stowaway status --issues --quiet")
		}
		for _, value := range types {
			for _, name := range strings.Split(value, ",") {
				if !slices.Contains(statusTypes, name) {
					return 2, fmt.Errorf("unknown status type %q. Choose from %s", name, strings.Join(statusTypes, ", "))
				}
				filter.types[name] = true
			}
		}
		p, err := worktree.Load(true)
		if err != nil {
			return 2, err
		}
		return run(p, args, filter)
	})
	execution.JSONFlag(c)
	c.Flags().StringArrayVar(&types, "type", nil, "Filter by type ("+strings.Join(statusTypes, ", ")+"). Separate types with commas")
	c.Flags().Bool("literal", false, "Treat each path as a single file, without expanding globs")
	c.Flags().Bool("issues", false, "Show only files that need attention")
	c.Flags().Bool("quiet", false, "With --issues, print nothing and exit 0 if issues exist, 1 if clear")
	c.Long = `See which files share edits and which stay local. Select a directory or quoted glob to narrow the tree, or a file to see its store, ignore rules and next steps.`
	c.Example = `stowaway status
stowaway status --issues
stowaway status .env
stowaway status services/api/ --type missing,broken`
	return c
}
