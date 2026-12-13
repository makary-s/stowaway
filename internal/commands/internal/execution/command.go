package execution

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/output"
)

type Options struct {
	Mode, Storage string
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

func UsageError(c *cobra.Command, err error) error {
	message := "  Usage\n" + c.UseLine()
	if example, _, _ := strings.Cut(c.Example, "\n"); example == c.CommandPath() || strings.HasPrefix(example, c.CommandPath()+" ") {
		message += "\nExample\n" + example
	}
	return fmt.Errorf("%w\n%s\nFor details\n%s --help", err, message, c.CommandPath())
}

func StorageFlag(c *cobra.Command) {
	c.Flags().StringArrayP("storage", "s", nil, "Choose a store by name, e.g. "+output.Code("-s dev"))
}

func options(c *cobra.Command) (Options, error) {
	f := c.Flags()
	mode := ""
	// pflag accepts repeated switches and explicit boolean values. Reject both
	// before any destructive command can act, but leave names after -- untouched.
	for _, arg := range os.Args[1:] {
		if arg == "--" {
			break
		}
		flag, _, value := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if !strings.HasPrefix(arg, "--") || !f.Changed(flag) || flag == "storage" {
			continue
		}
		if value || mode != "" {
			return Options{}, fmt.Errorf("expected a single %s without a value", output.ErrorCode("--"+flag))
		}
		mode = flag
	}
	selected := ""
	if f.Changed("storage") {
		names, _ := f.GetStringArray("storage")
		if len(names) != 1 || names[0] == "" || strings.HasPrefix(names[0], "-") {
			return Options{}, fmt.Errorf("expected exactly one storage name after %s", output.ErrorCode("-s"))
		}
		selected = names[0]
	}

	return Options{Mode: mode, Storage: selected}, nil
}
