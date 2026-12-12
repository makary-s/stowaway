package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"charm.land/fang/v2"
	"github.com/spf13/cobra"
	"stowaway/internal/rules"
)

func Run(script string) int {
	root := &cobra.Command{Use: "stowaway", Short: "Share ignored files across working copies"}
	code := 0
	stores := &cobra.Command{Use: "storage", Short: "Manage named stores", Args: cobra.NoArgs, RunE: func(c *cobra.Command, args []string) error { code = 2; return c.Help() }}
	root.AddCommand(stores)
	command := func(parent *cobra.Command, use, short string, check cobra.PositionalArgs) *cobra.Command {
		c := &cobra.Command{Use: use, Short: short, Args: check}
		c.RunE = func(cmd *cobra.Command, args []string) error {
			var err error
			code, err = runCommand(cmd, args, script)
			return err
		}
		parent.AddCommand(c)
		return c
	}
	status := command(root, "status [file]", "Inspect links, files and storage", cobra.MaximumNArgs(1))
	status.Flags().Bool("needs-attention", false, "Exit silently with code 0 when action is needed")
	add := command(root, "add <file-or-glob>...", "Save ignored files and link them to their snapshots", cobra.MinimumNArgs(1))
	sync := command(root, "sync", "Restore missing links from storage", cobra.NoArgs)
	remove := command(root, "remove <file>", "Exclude a path from future syncs", cobra.ExactArgs(1))
	apply := command(root, "apply <file>", "Write a snapshot as an ordinary file", cobra.ExactArgs(1))
	for _, c := range []*cobra.Command{add, sync, remove, apply} {
		c.Flags().StringArrayP("storage", "s", nil, "Select one named storage")
	}
	command(root, "attach [file]", "Reconnect detached files", cobra.MaximumNArgs(1))
	command(root, "detach [file]", "Make independent working files", cobra.MaximumNArgs(1))
	prune := command(root, "prune", "Preview or delete removed snapshots", cobra.NoArgs)
	prune.Flags().Bool("dry-run", false, "Preview deletions")
	prune.Flags().Bool("dangerous", false, "Delete eligible snapshots")
	prune.MarkFlagsMutuallyExclusive("dry-run", "dangerous")
	prune.MarkFlagsOneRequired("dry-run", "dangerous")
	hook := command(root, "shell-hook", "Inspect or configure the Bash hook", cobra.NoArgs)
	hook.Flags().Bool("on", false, "Enable for new Bash sessions")
	hook.Flags().Bool("off", false, "Disable the managed hook")
	hook.MarkFlagsMutuallyExclusive("on", "off")
	command(stores, "create <name>", "Create an empty store", cobra.ExactArgs(1))
	command(stores, "clone <source> <name>", "Copy a store", cobra.ExactArgs(2))
	command(stores, "rename <source> <name>", "Rename a store", cobra.ExactArgs(2))
	command(stores, "set-default <name>", "Select the default store", cobra.ExactArgs(1))
	sw := command(stores, "switch <name>", "Redirect existing links", cobra.ExactArgs(1))
	add.Flags().Bool("force", false, "Use the working version, including external file links")
	sync.Flags().Bool("force", false, "Replace local files and redirect external file links to the stored snapshots")
	sw.Flags().Bool("force", false, "Switch links even when multiple stores are in use")
	err := fang.Execute(context.Background(), root, fang.WithoutManpage(), fang.WithoutVersion(), fang.WithoutCompletions(),
		fang.WithErrorHandler(func(_ io.Writer, _ fang.Styles, err error) { fail("stowaway: " + err.Error()) }))
	if err != nil && code == 0 {
		return 2
	}
	return code
}

func runCommand(c *cobra.Command, args []string, script string) (int, error) {
	name := c.Name()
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
			return 2, fmt.Errorf("expected a single --%s without a value", flag)
		}
		mode = flag
	}
	if name == "shell-hook" {
		if mode != "" {
			mode = "--" + mode
		}
		return 0, shellHook(mode, script)
	}
	selected := ""
	if f.Changed("storage") {
		names, _ := f.GetStringArray("storage")
		if len(names) != 1 || names[0] == "" || strings.HasPrefix(names[0], "-") {
			return 2, fmt.Errorf("expected exactly one storage name after -s")
		}
		selected = names[0]
	}
	p, err := load(name == "status" || name == "sync" || name == "add" || name == "switch" || name == "attach")
	if err != nil {
		return 2, err
	}
	isStorage := c.Parent().Name() == "storage"
	var key string
	var keys, problems []string
	if name == "add" {
		keys, problems = rules.Expand(p.root, filepath.Join(p.root, p.scope), args)
		if len(keys) == 0 {
			return reportAdd(problems, nil)
		}
	} else if !isStorage && len(args) > 0 {
		key, err = projectPath(p.root, args[0])
		if err != nil {
			return 2, err
		}
	}
	if name == "status" {
		return status(p, key, mode == "needs-attention")
	}
	if mode == "dry-run" {
		return fileCommand(p, name, key, selected, mode, func() bool { return false })
	}
	exitSignal, closeSignals, err := watchSignals()
	if err != nil {
		return 2, err
	}
	defer closeSignals()
	stop := func() bool { return exitSignal() != 0 }
	lock, err := p.lock()
	if err != nil {
		return 2, err
	}
	defer lock.Close()
	if err = p.reload(); err != nil {
		return 2, err
	}
	var code int
	switch {
	case isStorage:
		code, err = storage(p, name, args, mode == "force", stop)
	case name == "add":
		code, err = addFiles(p, keys, selected, mode == "force", problems, stop)
	default:
		code, err = fileCommand(p, name, key, selected, mode, stop)
	}
	if stop() {
		code = exitSignal()
	}
	return code, err
}
