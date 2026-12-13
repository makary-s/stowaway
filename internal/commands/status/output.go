package status

import (
	"cmp"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/worktree"
)

func (s fileState) title() string {
	switch s.kind {
	case linkedFile:
		return "Linked · " + s.owner
	case missing:
		return "Missing"
	case regularFile:
		return "Local"
	case directory:
		return "Not shared · directory"
	case specialFile:
		return "Not shared · special file"
	case brokenLink:
		return "Not shared · broken symlink"
	case externalLink:
		return "Not shared · external symlink"
	case obsoleteLink:
		return "Broken link"
	default:
		return "Cannot inspect"
	}
}

type hintContext struct {
	detail, onePath           bool
	multipleStores, connected bool
	differentVersions         bool
}

func (s fileStatus) hint(path string, ctx hintContext, ignoreFiles []string) string {
	arg := output.Arg(path)
	switch {
	case s.kind == unknown:
		return "Check access to the file and its parent directories."
	case s.kind == obsoleteLink:
		if ctx.multipleStores {
			return "Run stowaway link --prune inside a directory that uses just one store."
		}
		if ctx.onePath {
			return "The shared file is gone. To remove the broken link, run\nstowaway link --prune " + arg
		}
		return "To remove broken Stowaway links and restore missing files, run\nstowaway link --prune"
	case s.kind == brokenLink:
		return "Check the link target. Stowaway cannot verify ownership and will leave it alone."
	case s.kind == externalLink:
		return "Check the target before sharing. The link points outside this store."
	case s.kind == directory || s.kind == specialFile:
		return "Stowaway needs a regular file. Check what occupies this path."
	case s.kind == linkedFile:
		if ctx.detail {
			return "Edits are shared. To edit privately, run\nstowaway unlink --keep " + arg
		}
		if !s.ignored {
			return "Edits are still shared. Inspect a file before editing it privately.\n" + hints.Status(path)
		}
		return ""
	case !s.ignored:
		rules := "the project's ignore rules"
		if len(ignoreFiles) > 0 {
			rules = strings.Join(ignoreFiles, ", ")
		}
		if s.kind == regularFile && ctx.detail && !ctx.multipleStores && !s.otherStore && !s.stored {
			return "Only ignored files can be shared. Update " + rules + " to ignore this file, then run\nstowaway link " + arg
		}
		return "Only ignored files can be shared. Check " + rules + "."
	case s.otherStore && s.owner == "":
		if !ctx.detail {
			return "Several stores have this file. Inspect one path to see the choices.\n" + hints.Status(path)
		}
		message := "Edits stay here. Compare with a specific store."
		for _, name := range s.candidates {
			if !strings.HasPrefix(name, "-") {
				message += "\nstowaway diff -s " + output.Arg(name) + " " + arg
			}
		}
		return message
	case s.kind == regularFile && s.stored:
		selector := ""
		if s.otherStore || ctx.multipleStores {
			if strings.HasPrefix(s.owner, "-") {
				return "Rename the store without a leading dash before selecting it."
			}
			selector = " -s " + output.Arg(s.owner)
		}
		if !ctx.detail || ctx.multipleStores || (s.otherStore && ctx.connected) {
			command := "stowaway diff" + selector
			if ctx.onePath {
				command += " " + arg
			}
			return "Compare local and shared versions with\n" + command
		}
		if ctx.differentVersions {
			store := ""
			if s.otherStore {
				store = s.owner
			}
			return "Edits stay here. " + hints.Conflict(path, store)
		}
		return "Contents match. Edits stay here until you reconnect with\nstowaway link" + selector + " " + arg
	case ctx.multipleStores:
		return "Run this command inside a directory that uses just one store.\nstowaway status"
	case s.kind == missing && s.stored:
		if ctx.onePath {
			return "Restore this file with\nstowaway link " + arg
		}
		return "Restore missing links with\nstowaway link"
	case s.kind == missing:
		return "No local or shared file here. Check the path and available stores.\nstowaway storage"
	default:
		return "To share this file, run\nstowaway link " + arg
	}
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

func printFile(p *worktree.Tree, s fileStatus, context hintContext) {
	display := output.ScopedPath(p.Scope, s.key)
	output.Result(output.Code(display)+" · "+s.title(), s.category().marker())
	if s.inspectErr != nil {
		output.Say("  " + s.inspectErr.Error())
	}
	output.Hint(s.hint(display, context, p.IgnoreFiles))
	output.Say("")
}

func printDetails(target string, ignored bool) {
	if target != "" {
		output.Prose("  Target: " + output.Code(output.ShortPath(target)))
	}
	if ignored {
		output.Detail("  Ignore rules: matched")
	} else {
		output.Detail("  Ignore rules: no match")
	}
}

func printProject(p *worktree.Tree) {
	id, err := url.PathUnescape(p.Project)
	if err != nil || strings.ContainsAny(id, "\r\n\x1b") {
		id = p.Project
	}
	if digest := filepath.Base(id); strings.HasPrefix(id, "git/") && len(digest) == 64 {
		id = strings.TrimSuffix(id, digest) + digest[:12]
	}
	output.Detail("Project: " + id + " · " + filepath.Clean(p.Scope))
}

func printOwner(s fileStatus, dir, project string) {
	output.Detail("Store: " + s.owner)
	if s.stored || s.kind == linkedFile {
		output.Detail("Shared file: " + output.ShortPath(filepath.Join(dir, project, s.key)))
	} else {
		output.Detail("Directory: " + output.ShortPath(dir))
	}
}

func printMultipleStores()              { output.Say("  Stores available for this path") }
func printStoreOption(name, dir string) { output.Prose("    " + name + "  " + output.ShortPath(dir)) }

type group struct {
	title, hint string
	paths       []string
}

func printSummary(p *worktree.Tree, files []fileStatus, attention int, multiple bool) {
	groups := map[fileState]*group{}
	byCategory := make(map[category][]*group)
	for _, s := range files {
		path := output.ScopedPath(p.Scope, s.key)
		g := groups[s.fileState]
		if g == nil {
			g = &group{title: s.title()}
			if !s.ignored {
				g.title += " — outside ignore rules"
			}
			if (multiple || s.kind == obsoleteLink || s.otherStore) && s.owner != "" && s.kind != linkedFile {
				g.title += " · " + s.owner
			}
			groups[s.fileState] = g
			c := s.category()
			byCategory[c] = append(byCategory[c], g)
		}
		display := path
		if s.inspectErr != nil {
			display += " — " + s.inspectErr.Error()
		}
		g.paths = append(g.paths, display)
		g.hint = s.hint(path, hintContext{onePath: len(g.paths) == 1, multipleStores: multiple}, p.IgnoreFiles)
	}
	if len(groups) == 0 {
		output.Heading("No shared files here yet.")
		output.Hint("Start with an existing ignored file.\nExample\nstowaway link .env")
		output.Hint("Already shared it elsewhere? Compare the project and directory in both copies, then check stores.\nstowaway storage")
	} else {
		output.Heading(fmt.Sprintf("Files %d · Need attention %d", len(files), attention))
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
	output.Say("")
}

func printStore(store, dir string, useDefault bool) {
	label := store
	if useDefault && store != "default" {
		label += " (default)"
	}
	output.Detail("Store: " + label + " · " + output.ShortPath(dir))
}

func printLocations(scope string, locations []string) {
	if len(locations) > 0 {
		output.Say("  Linked in:")
		for _, dir := range locations {
			output.Prose("    " + output.Code(output.ScopedPath(scope, dir)))
		}
	}
}
