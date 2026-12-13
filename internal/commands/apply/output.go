package apply

import (
	"errors"
	"fmt"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/hints"
)

func failureText(store string) batch.FailureText {
	return func(path string, err error) string {
		switch {
		case errors.Is(err, errMissingSnapshot):
			return fmt.Sprintf("No shared file in %s. Check the path. To find another store, run\nstowaway storage", store)
		case errors.Is(err, errLink):
			return "Link kept. Check its target with\n" + hints.Status(path)
		case errors.Is(err, errDifferent):
			return fmt.Sprintf("Working file differs from the snapshot in %s. Move it aside before applying the snapshot.", store)
		}
		return ""
	}
}

func describe(r result) batch.Description {
	if r.identical {
		return batch.Description{Title: "Already matches the snapshot in " + r.store, Unchanged: true}
	}
	return batch.Description{Title: "Applied snapshots from " + r.store + " as local files"}
}
