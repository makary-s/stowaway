package commands

import (
	"context"
	"io"

	"charm.land/fang/v2"
	"github.com/spf13/cobra"

	"stowaway/internal/commands/add"
	"stowaway/internal/commands/apply"
	"stowaway/internal/commands/attach"
	"stowaway/internal/commands/detach"
	"stowaway/internal/commands/hook"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/commands/prune"
	"stowaway/internal/commands/remove"
	"stowaway/internal/commands/status"
	"stowaway/internal/commands/storage"
	"stowaway/internal/commands/sync"
)

func Run(script string) int {
	root := &cobra.Command{Use: "stowaway", Short: "Share ignored files across working copies"}
	code := 0
	root.AddCommand(
		storage.New(&code),
		status.New(&code),
		add.New(&code),
		sync.New(&code),
		remove.New(&code),
		apply.New(&code),
		attach.New(&code),
		detach.New(&code),
		prune.New(&code),
		hook.New(&code, script),
	)
	err := fang.Execute(context.Background(), root, fang.WithoutManpage(), fang.WithoutVersion(), fang.WithoutCompletions(),
		fang.WithErrorHandler(func(_ io.Writer, _ fang.Styles, err error) { output.Fail("stowaway: " + err.Error()) }))
	if err != nil && code == 0 {
		return 2
	}
	return code
}
