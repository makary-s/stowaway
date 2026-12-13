package execution

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

type Options struct {
	Mode, Storage string
}

type Handler func([]string, Options) (int, error)

func Command(code *int, use, short string, check cobra.PositionalArgs, handle Handler) *cobra.Command {
	c := &cobra.Command{Use: use, Short: short, Args: check}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		opts, err := options(cmd)
		if err != nil {
			return err
		}
		*code, err = handle(args, opts)
		return err
	}
	return c
}

func StorageFlag(c *cobra.Command) {
	c.Flags().StringArrayP("storage", "s", nil, "Select one named storage")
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
			return Options{}, fmt.Errorf("expected a single --%s without a value", flag)
		}
		mode = flag
	}
	selected := ""
	if f.Changed("storage") {
		names, _ := f.GetStringArray("storage")
		if len(names) != 1 || names[0] == "" || strings.HasPrefix(names[0], "-") {
			return Options{}, fmt.Errorf("expected exactly one storage name after -s")
		}
		selected = names[0]
	}

	return Options{Mode: mode, Storage: selected}, nil
}
