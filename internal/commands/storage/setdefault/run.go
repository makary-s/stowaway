package setdefault

import (
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/storage"
)

func run(stores *storage.Catalog, args []string) (int, error) {
	name := args[0]

	previous := stores.DefaultStore()
	if err := stores.SetDefault(name); err != nil {
		return 2, err
	}
	if name == previous {
		output.Say("Default storage is already " + name + ".")
	} else {
		output.Say("Default storage: " + name + " (was " + previous + ")")
	}
	return 0, nil
}
