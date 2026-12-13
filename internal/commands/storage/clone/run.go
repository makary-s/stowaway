package clone

import (
	"errors"

	"stowaway/internal/commands/internal/output"
	"stowaway/internal/storage"
)

func run(stores *storage.Catalog, args []string) (int, error) {
	name := args[0]

	if name == "" {
		return 2, errors.New("Expected a source storage.")
	}
	if err := stores.Create(args[1], name); err != nil {
		return 2, err
	}
	output.Result("Cloned storage "+name+" to "+args[1]+".", output.SuccessMarker)
	return 0, nil
}
