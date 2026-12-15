package storage

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/commands/storage/clone"
	"stowaway/internal/commands/storage/create"
	"stowaway/internal/commands/storage/rename"
	"stowaway/internal/commands/storage/setdefault"
	"stowaway/internal/commands/storage/switchstore"
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	stores := execution.Command(code, "storage", "List and manage stores", cobra.NoArgs, list)
	stores.Long = "Run without arguments to see all stores. Each holds a separate set of shared files. Clone a store to try changes privately."
	stores.Example = `# Copy the files without changing any links
stowaway storage clone default dev
# Point existing links under this directory at the copy
stowaway storage switch dev`
	stores.AddCommand(
		execution.Command(code, "list", "Show all stores, their locations and the default", cobra.NoArgs, list),
		create.New(code),
		clone.New(code),
		rename.New(code),
		setdefault.New(code),
		switchstore.New(code),
	)
	return stores
}

func list(_ []string, _ execution.Options) (int, error) {
	p, err := worktree.Load(false, worktree.CatalogOnly)
	if err != nil {
		return 2, err
	}
	for _, name := range p.Storage.StoreNames() {
		dir, err := p.Storage.StoreDir(name)
		if err != nil {
			return 2, err
		}
		if name == p.Storage.DefaultStore() {
			name += " (default)"
		}
		output.Field("Store", name)
		output.Detail("  " + output.ShortPath(dir))
	}
	output.Hint("To see which store your files use, run\nstowaway status")
	return 0, nil
}
