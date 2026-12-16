package execution

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"stowaway/internal/commands/internal/output"
	"stowaway/internal/selection"
)

type Options struct {
	Kinds                                       map[string]selection.Kind
	JSON, Literal, RestoreOnly, ReplaceSymlinks bool
	Expect                                      string
	Report                                      *Report
	Mode, Storage                               string
	Discover, Yes, DryRun, Keep, Forget, Prune  bool
	Quiet, Force                                bool
}

type Handler func([]string, Options) (int, error)

func Command(code *int, use, short string, check cobra.PositionalArgs, handle Handler) *cobra.Command {
	c := &cobra.Command{Use: use, Short: short}
	c.Args = func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			argsExpected := strings.Fields(cmd.Use)[1:]
			if len(args) < len(argsExpected) {
				return UsageError(cmd, fmt.Errorf("missing %s for %s", output.ErrorCode(argsExpected[len(args)]), output.ErrorCode(cmd.CommandPath())))
			}
			if len(args) > len(argsExpected) {
				return UsageError(cmd, fmt.Errorf("unexpected argument %q for %s", args[len(argsExpected)], output.ErrorCode(cmd.CommandPath())))
			}
			return UsageError(cmd, err)
		}
		return nil
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		opts, err := options(cmd)
		if err != nil {
			return UsageError(cmd, err)
		}
		*code, err = handle(args, opts)
		return err
	}
	return c
}

// Mutation collects per-file outcomes through the entire operation, including
// partial failures, and prints one response after the writer lock is released.
func Mutation(handle Handler) Handler {
	return func(args []string, opts Options) (int, error) {
		if !opts.JSON {
			return handle(args, opts)
		}
		opts.Report = &Report{SchemaVersion: 1, DryRun: opts.DryRun, Results: []Result{}}
		code, err := handle(args, opts)
		opts.Report.Error = ProblemFor(err)
		if code >= 128 && err == nil {
			opts.Report.Error = &Problem{"interrupted", "Interrupted. Check status before retrying."}
		}
		if err := WriteJSON(opts.Report); err != nil {
			return 2, err
		}
		return code, nil
	}
}

func JSONFlag(c *cobra.Command) {
	c.Flags().Bool("json", false, "Print a machine-readable JSON result")
}

func Usage(c *cobra.Command) string {
	if !c.HasParent() {
		return c.UseLine() + "\n" + c.CommandPath() + " <command> [flags]"
	}
	if c.HasAvailableSubCommands() {
		return c.CommandPath() + " [command]"
	}
	usage := strings.TrimSuffix(c.UseLine(), " [flags]")
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if !f.Hidden && f.Name != "help" {
			usage = c.UseLine()
		}
	})
	return usage
}

func UsageError(c *cobra.Command, err error) error {
	message := "  Usage\n" + Usage(c)
	if example, _, _ := strings.Cut(c.Example, "\n"); example == c.CommandPath() || strings.HasPrefix(example, c.CommandPath()+" ") {
		message += "\nExample\n" + example
	}
	return fmt.Errorf("%w\n%s\nFor details\n%s --help", err, message, c.CommandPath())
}

func StorageFlag(c *cobra.Command) {
	c.Flags().StringArrayP("storage", "s", nil, "Choose a store by name")
}

func options(c *cobra.Command) (Options, error) {
	f := c.Flags()
	var opts Options
	seen := map[string]bool{}
	// pflag accepts repeated switches and explicit boolean values. Reject both
	// before any destructive command can act, but leave names after -- untouched.
	for _, arg := range os.Args[1:] {
		if arg == "--" {
			break
		}
		flag, _, value := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if !strings.HasPrefix(arg, "--") || !f.Changed(flag) || f.Lookup(flag).NoOptDefVal == "" {
			continue
		}
		if value || seen[flag] {
			return Options{}, fmt.Errorf("expected a single %s without a value", output.ErrorCode("--"+flag))
		}
		seen[flag] = true
		switch flag {
		case "force":
			opts.Force = true
		case "yes":
			opts.Yes = true
		case "json":
			opts.JSON = true
		case "literal":
			opts.Literal = true
		case "restore-only":
			opts.RestoreOnly = true
		case "replace-symlinks":
			opts.ReplaceSymlinks = true
		case "quiet":
			opts.Quiet = true
		case "dry-run":
			opts.DryRun = true
		case "keep":
			opts.Keep = true
		case "forget":
			opts.Forget = true
		case "prune":
			opts.Prune = true
		default:
			if opts.Mode != "" {
				return Options{}, fmt.Errorf("choose either --%s or --%s", opts.Mode, flag)
			}
			opts.Mode = flag
		}
	}
	if f.Changed("expect") {
		tokens, _ := f.GetStringArray("expect")
		if len(tokens) != 1 || tokens[0] == "" {
			return Options{}, fmt.Errorf("expected a single non-empty version after --expect")
		}
		opts.Expect = tokens[0]
	}
	selected := ""
	if f.Changed("storage") {
		names, _ := f.GetStringArray("storage")
		if len(names) != 1 || names[0] == "" || strings.HasPrefix(names[0], "-") {
			return Options{}, fmt.Errorf("expected exactly one storage name after %s", output.ErrorCode("-s"))
		}
		selected = names[0]
	}

	opts.Storage = selected
	return opts, nil
}
