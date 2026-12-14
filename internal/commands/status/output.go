package status

import (
	"errors"
	"path/filepath"
	"strings"

	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func (s fileState) title() string {
	switch s.kind {
	case linkedFile:
		if s.trackedBy != "" {
			return "Linked · " + s.owner + " · tracked by " + s.trackedBy
		}
		return "Linked · " + s.owner
	case missing:
		return "Missing"
	case regularFile, externalLink:
		return "Local"
	case directory:
		return "Not shared · directory"
	case specialFile:
		return "Not shared · special file"
	case brokenLink:
		return "Not shared · broken symlink"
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
	case errors.Is(s.inspectErr, filesystem.ErrProtected):
		if s.kind == linkedFile {
			return "To detach this link and keep the shared copy, run\nstowaway drop " + arg
		}
		return ""
	case s.trackedBy != "" && s.kind != linkedFile:
		if s.tree {
			return "This folder or its contents are tracked by " + s.trackedBy + ". Share individual ignored, untracked files instead."
		}
		return "This path is tracked by " + s.trackedBy + ". Stowaway will leave it unchanged."
	case s.kind == unknown:
		return "Check access to the file and its parent directories."
	case s.inspectErr != nil:
		if s.kind == linkedFile {
			return "Edits are still shared. To keep a local copy, run\nstowaway drop --keep " + arg
		}
		return ""
	case s.kind == obsoleteLink:
		if ctx.multipleStores {
			return "Run stowaway --prune inside a directory that uses just one store."
		}
		if !ctx.onePath {
			path = ""
		}
		return hints.Broken(path, "")
	case s.kind == brokenLink:
		return hints.BrokenExternal
	case s.kind == directory || s.kind == specialFile:
		return "Stowaway needs a regular file. Check what occupies this path."
	case s.kind == linkedFile:
		if ctx.detail {
			return "Edits are shared. To edit privately, run\nstowaway drop --keep " + arg
		}
		if !s.ignored {
			return "Edits are still shared. Inspect a file before editing it privately.\n" + hints.Status(path)
		}
		return ""
	case !s.ignored:
		if !ctx.detail {
			return hints.OutsideRules
		}
		rules := "the project's ignore rules"
		if len(ignoreFiles) > 0 {
			rules = strings.Join(ignoreFiles, ", ")
		}
		if s.kind == regularFile && ctx.detail && !ctx.multipleStores && !s.otherStore && !s.stored {
			return "Only ignored files can be shared. Update " + rules + " to ignore this file, then run\nstowaway " + hints.PathArg(path)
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
	case s.stored && (s.kind == regularFile || s.kind == externalLink):
		selector := ""
		if s.otherStore || ctx.multipleStores {
			if strings.HasPrefix(s.owner, "-") {
				return "Rename the store without a leading dash before selecting it."
			}
			selector = " -s " + output.Arg(s.owner)
		}
		command := "stowaway diff" + selector
		if s.kind == externalLink {
			return hints.External + "\nCompare the versions with\n" + command + " " + arg
		}
		if s.tree {
			return "Compare the entire directory before replacing either version.\n" + command + " " + arg
		}
		if ctx.multipleStores || (s.otherStore && ctx.connected) {
			if ctx.onePath {
				command += " " + arg
			}
			return "Compare local and shared versions with\n" + command
		}
		if !ctx.detail || ctx.differentVersions {
			store := ""
			if s.otherStore {
				store = s.owner
			}
			if !ctx.onePath {
				path = ""
			}
			return hints.Local(path, store)
		}
		return "Contents match. Edits stay here until you reconnect with\nstowaway" + selector + " " + hints.PathArg(path)
	case s.kind == externalLink:
		return "The target stays in place. Preview importing its contents with\nstowaway --use-local --replace-symlinks --dry-run " + hints.PathArg(path)
	case ctx.multipleStores:
		return "Run this command inside a directory that uses just one store.\nstowaway status"
	case s.kind == missing && s.stored && s.tree:
		return "Restore this directory with\nstowaway --restore-only " + hints.PathArg(path)
	case s.kind == missing && s.stored:
		if ctx.onePath {
			return "Restore this file with\nstowaway " + hints.PathArg(path)
		}
		return "Restore missing links with\nstowaway"
	case s.kind == missing:
		return "No local or shared file here. Check the path and available stores.\nstowaway storage"
	default:
		if s.tree {
			return "To share this entire directory, run\nstowaway " + hints.PathArg(path)
		}
		return "To share this file, run\nstowaway " + hints.PathArg(path)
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

func printFile(p *worktree.Tree, s fileStatus) {
	display := output.ScopedPath(p.Scope, s.key)
	if s.tree {
		display += "/"
	}
	output.Result(output.Code(display)+" · "+s.title(), s.category().marker())
	if s.inspectErr != nil {
		output.Say("  " + s.inspectErr.Error())
	}
	output.Say("")
}

func printDetails(target string, ignored bool) {
	if target != "" {
		output.PathField("Target", target)
	}
	if ignored {
		output.Detail("  Ignore rules: matched")
	} else {
		output.Detail("  Ignore rules: no match")
	}
}

func printProject(p *worktree.Tree, indent string) {
	id := p.DisplayID
	if strings.ContainsAny(id, "\r\n\x1b") {
		id = p.Project
	}
	output.Detail(indent + "Project: " + id + " · " + filepath.Clean(p.Scope))
}

func printOwner(s fileStatus, dir, project string) {
	output.Detail("  Store: " + s.owner)
	if s.stored || s.kind == linkedFile {
		output.PathField("Shared file", filepath.Join(dir, project, s.key))
	} else {
		output.PathField("Directory", dir)
	}
}

func printMultipleStores()              { output.Say("  Stores available for this path") }
func printStoreOption(name, dir string) { output.Prose("    " + name + "  " + output.ShortPath(dir)) }

func printStore(store, dir string, useDefault bool) {
	label := store
	if useDefault && store != "default" {
		label += " (default)"
	}
	output.Detail("Store: " + label + " · " + output.ShortPath(dir))
}
