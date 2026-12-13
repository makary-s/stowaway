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
		output.Result("Default storage is already "+name+".", output.NeutralMarker)
	} else {
		output.Result("Default storage: "+name+" (was "+previous+")", output.SuccessMarker)
	}
	return 0, nil
}
