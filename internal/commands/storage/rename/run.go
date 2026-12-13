package rename

import (
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/storage"
)

func run(stores *storage.Catalog, args []string) (int, error) {
	name := args[0]

	if err := stores.Rename(name, args[1]); err != nil {
		return 2, err
	}
	if name == args[1] {
		output.Say("Storage is already named " + name + ".")
	} else {
		output.Say("Renamed storage " + name + " to " + args[1] + ".")
	}
	return 0, nil
}
