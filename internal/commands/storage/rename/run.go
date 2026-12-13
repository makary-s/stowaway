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
		output.Result("Storage is already named "+name+".", output.NeutralMarker)
	} else {
		output.Result("Renamed storage "+name+" to "+args[1]+".", output.SuccessMarker)
	}
	return 0, nil
}
