package unlink

import (
	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
	"strings"
)

func failureText(path string, err error) string {
	switch err {
	case errUnlinked:
		return "No matching Stowaway link. Check the file with\n" + hints.Status(path)
	case errBroken:
		return "Broken Stowaway link. To clean it up, run\nstowaway link --prune " + output.Arg(path)
	}
	return ""
}

func (r result) localOutcome() string {
	if !r.linked {
		return "Local path unchanged"
	}
	if r.keep {
		if r.preview {
			return "Would keep local copies"
		}
		return "Kept local copies"
	}
	if r.preview {
		return "Would remove links"
	}
	return "Removed links"
}

func describe(r result, _ string) batch.Description {
	shared := "shared files kept in "
	if r.forget {
		shared = "deleted shared files from "
		if r.preview {
			shared = "would delete shared files from "
		}
	}
	if r.directory {
		shared = strings.Replace(shared, "files", "directories", 1)
	}
	action := "unlinked"
	if r.keep {
		action = "kept"
	}
	if r.forget {
		action = "forgotten"
		if r.keep {
			action = "kept_and_forgotten"
		}
	}
	return batch.Description{Action: action, Title: r.localOutcome() + " · " + shared + r.store, Preview: r.preview}
}
