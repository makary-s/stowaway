package status

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"

	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
)

func (s fileState) title() string {
	state := "Local only"
	switch s.kind {
	case unknown:
		state = "Cannot inspect"
	case linkedFile:
		state = "Shared · linked to " + s.store
	case missing:
		state = "Missing"
	case directory:
		state = "Not shared · directory"
	case specialFile:
		state = "Not shared · special file"
	case brokenLink:
		state = "Not shared · broken symlink"
	case externalLink:
		state = "Not shared · external symlink"
	case unlinkedFile:
		state = "Local file instead of a shared link"
	}
	if s.localOnly() {
		state += " · detached"
	} else if s.detached {
		state += " · detach incomplete"
	}

	return state
}

type hintContext struct {
	singleFile, multipleStores, differentVersions bool
}

func (s fileStatus) hint(path string, context hintContext) string {
	arg := output.Arg(path)
	hint := ""
	switch {
	case s.kind == unknown:
		hint = "Check access to the file and its parent directories."
	case s.removed && s.kind == linkedFile:
		hint = "Edits are still shared. Detach before making private changes."
		if context.singleFile {
			hint = "Edits are still shared. To work privately, run\nstowaway detach " + arg
		}
	case s.removed:
		hint = "Sync skips this path. The stored version is kept until cleanup."
	case !s.ignored && s.kind == linkedFile:
		hint = "Edits are still shared. Check your ignore rules before restoring links."
	case !s.ignored:
		hint = "Only ignored files can be shared. Check the project's ignore rules."
	case s.detached && s.kind == linkedFile:
		hint = "Edits are still shared. Check the link before retrying detach."
	case s.localOnly():
		hint = "Sync skips private files. For reconnection options, see\nstowaway attach --help"
		if context.singleFile {
			hint = "Sync skips this path. To reconnect, run\nstowaway attach " + arg
			if context.differentVersions {
				hint = hints.DifferentVersions(path, s.owner)
			}
		}
	case s.detached:
		hint = "Check what occupies this path before reconnecting the file."
	case s.kind == linkedFile:
		if context.singleFile {
			hint = "Edits are shared. For private changes, run\nstowaway detach " + arg
		}
	case s.kind == brokenLink:
		hint = "Repair the link or move it aside. Even " + output.Code("sync --force") + " skips broken links."
	case s.kind == directory || s.kind == specialFile:
		hint = "Stowaway needs a regular file. Check what occupies this path."
	case context.multipleStores:
		hint = "In a directory that uses just one store, run\nstowaway status"
	case s.kind == missing && s.stored:
		hint = "To restore missing links under this directory, run\nstowaway sync"
	case s.kind == missing:
		hint = "No local or shared file here. Check the path and run\nstowaway storage"
	case s.stored:
		hint = "Compare local files with the stored versions before replacing either."
		if context.singleFile {
			hint = "Compare the file with the stored version below before replacing either."
		}
	case s.kind == externalLink:
		hint = "Check the target before sharing. The link points outside this store."
	default:
		hint = "To share this file, run\nstowaway add " + arg
	}

	return hint
}

func (c category) marker() output.GroupMarker {
	switch c {
	case needsAttention:
		return output.IssueMarker
	case shared:
		return output.SuccessMarker
	default:
		return output.NeutralMarker
	}
}

func printFile(scope string, s fileStatus, context hintContext) {
	display := output.ScopedPath(scope, s.key)
	output.Result(output.Code(display)+" · "+s.title(), s.category().marker())
	if s.inspectErr != nil {
		output.Say("  " + s.inspectErr.Error())
	}
	if s.removed {
		output.Say("  Removed from future syncs")
	}
	output.Hint(s.hint(display, context))
	output.Say("")
}

func printDetails(target string, ignored bool) {
	if target != "" {
		output.Say("  Target: " + output.Code(output.ShortPath(target)))
	}
	if ignored {
		output.Detail("  Ignore rules: matched")
	} else {
		output.Detail("  Ignore rules: no match")
	}
}

func printOwner(s fileStatus, dir, project string) {
	output.Detail("  Store: " + s.owner)
	if s.stored || s.store != "" || s.localOnly() || s.removed {
		output.Detail("  Shared file: " + filepath.Join(dir, project, s.key))
	} else {
		output.Detail("  Directory: " + dir)
	}
}

func printMultipleStores()              { output.Say("  Storage: multiple stores under this directory") }
func printStoreOption(name, dir string) { output.Say("    " + name + "  " + dir) }

type groupKey struct {
	fileState
	owner string
}

type group struct {
	title, hint string
	paths       []string
}

func printSummary(scope string, files []fileStatus, attention int, multiple bool) {
	groups := map[groupKey]*group{}
	byCategory := make(map[category][]*group)
	detached := 0
	for _, s := range files {
		if s.localOnly() {
			detached++
		}
		key := groupKey{fileState: s.fileState}
		if s.kind == unknown {
			key.store = ""
		}
		if multiple && s.store == "" {
			key.owner = s.owner
		}
		g := groups[key]
		if g == nil {
			g = &group{title: s.title()}
			if !key.ignored {
				g.title += " — outside ignore rules"
			}
			if key.removed {
				g.title += " — removed from future syncs"
			}
			if key.owner != "" {
				g.title += " · " + key.owner
			}
			groups[key] = g
			c := s.category()
			byCategory[c] = append(byCategory[c], g)
		}
		path := output.ScopedPath(scope, s.key)
		display := path
		if s.inspectErr != nil {
			display += " — " + s.inspectErr.Error()
		}
		g.paths = append(g.paths, display)
		if len(g.paths) == 1 && s.ignored && (s.localOnly() || s.kind == unlinkedFile) {
			g.hint = "Inspect this file with\n" + hints.Status(path)
		} else {
			g.hint = s.hint(path, hintContext{multipleStores: multiple})
		}
	}
	if len(groups) == 0 {
		output.Heading("No shared files here yet.")
		output.Hint("To share an existing ignored file\nstowaway add <file>\nExample\nstowaway add .env")
		output.Say("\n  Already shared it elsewhere? Check the project and store in both copies.")
	}
	for _, c := range []category{needsAttention, neutral, shared} {
		items := byCategory[c]
		slices.SortFunc(items, func(a, b *group) int { return cmp.Compare(a.title, b.title) })
		for _, g := range items {
			output.Say("")
			output.Group(g.title, g.paths, c.marker())
			output.Hint(g.hint)
		}
	}
	if len(files) > 0 && output.Interactive() {
		output.Say("")
		output.Detail(fmt.Sprintf("Files %d · Need attention %d · Detached %d", len(files), attention, detached))
	}
	output.Say("")
}

func printStore(scope, store, dir string, useDefault bool, locations []string) {
	label := store
	if useDefault && store != "default" {
		label += " (default)"
	}
	output.Detail("Store: " + label + " · " + dir)
	if len(locations) > 0 {
		output.Say("  Linked in:")
		for _, dir := range locations {
			output.Say("    " + output.Code(output.ScopedPath(scope, dir)))
		}
	}
}
