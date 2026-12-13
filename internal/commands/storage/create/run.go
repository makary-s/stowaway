package create

import (
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/storage"
)

func run(stores *storage.Catalog, args []string) (int, error) {
	name := args[0]

	if err := stores.Create(name, ""); err != nil {
		return 2, err
	}
	output.Result("Created storage "+name+".", output.SuccessMarker)
	return 0, nil
}
