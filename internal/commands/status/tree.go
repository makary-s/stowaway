package status

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/worktree"
)

type node struct {
	children map[string]*node
	file     *fileStatus
}

func (n *node) add(path string, file *fileStatus) {
	for _, part := range strings.Split(path, "/") {
		if n.children == nil {
			n.children = make(map[string]*node)
		}
		if n.children[part] == nil {
			n.children[part] = &node{}
		}
		n = n.children[part]
	}
	n.file = file
}

func (n *node) print(prefix string, multiple, single bool) {
	names := slices.Sorted(maps.Keys(n.children))
	for i, name := range names {
		child := n.children[name]
		branch, indent := "├── ", "│   "
		if single {
			branch = ""
		} else if i == len(names)-1 {
			branch, indent = "└── ", "    "
		}
		// Collapse paths until a branch or a file with its own status.
		for child.file == nil && len(child.children) == 1 {
			for part, next := range child.children {
				name += "/" + part
				child = next
			}
		}
		line := prefix + branch
		if child.file == nil {
			output.Say(line + output.Code(name))
		} else {
			output.Say(child.file.row(line, name, multiple))
		}
		if len(child.children) > 0 {
			child.print(prefix+indent, multiple, false)
		}
	}
}

func (s fileStatus) row(prefix, path string, multiple bool) string {
	if s.tree {
		path += "/"
	}
	line := prefix + s.category().marker().Symbol() + " " + path
	switch s.kind {
	case regularFile, externalLink:
	case linkedFile:
		if !s.ignored {
			line += " · Linked"
		}
	default:
		line += " · " + s.title()
	}
	if s.trackedBy != "" {
		line += " · tracked by " + s.trackedBy
	} else if !s.ignored {
		line += " · outside ignore rules"
	}
	if (multiple || s.otherStore || s.kind == obsoleteLink) && s.owner != "" {
		line += " · " + s.owner
	}
	if s.inspectErr != nil {
		line += " — " + s.inspectErr.Error()
	}
	if s.target != "" {
		line = output.LinkTarget(line, s.target)
	}
	return line
}

func printSummary(p *worktree.Tree, files []fileStatus, attention int, inv *inventory, filter statusFilter) {
	multiple := len(inv.Visible) > 1
	if len(files) == 0 {
		if len(filter.types) > 0 {
			output.Heading("No files match the selected types.")
		} else {
			output.Heading("No shared files here yet.")
			output.Hint(hints.Start(len(p.DefaultLinks) > 0))
			output.Hint("Already shared it elsewhere? Compare the project and directory in both copies, then check stores.\nstowaway storage")
		}
		output.Say("")
		return
	}
	var root node
	type label struct {
		name     string
		category category
	}
	counts := map[label]int{}
	groups := map[fileState]int{}
	group := func(state fileState) fileState {
		if state.kind == externalLink {
			state.kind = regularFile
		}
		return state
	}
	dirs, untyped := 0, 0
	for i, s := range files {
		if s.tree {
			dirs++
		} else if s.unknownKind {
			untyped++
		}
		root.add(output.ScopedPath(p.Scope, s.key), &files[i])
		counts[label{s.kind.statusType(), s.category()}]++
		groups[group(s.fileState)]++
	}
	if filter.issues {
		output.Heading(fmt.Sprintf("Issues %d", attention))
	} else if untyped > 0 {
		output.Heading(fmt.Sprintf("Files %d · Directories %d · Unknown type %d · Need attention %d", len(files)-dirs-untyped, dirs, untyped, attention))
	} else if dirs > 0 {
		output.Heading(fmt.Sprintf("Files %d · Directories %d · Need attention %d", len(files)-dirs, dirs, attention))
	} else {
		output.Heading(fmt.Sprintf("Files %d · Need attention %d", len(files), attention))
	}
	var legend []string
	for _, name := range statusTypes {
		for _, c := range []category{shared, neutral, needsAttention} {
			if count := counts[label{name, c}]; count > 0 {
				legend = append(legend, fmt.Sprintf("%s %s%s %d", c.marker().Symbol(), strings.ToUpper(name[:1]), name[1:], count))
			}
		}
	}
	output.Prose("  " + strings.Join(legend, "   "))
	output.Say("")
	root.print("  ", multiple, len(files) == 1)
	output.Say("")
	seen := map[string]bool{}
	for _, s := range files {
		if s.kind == linkedFile && s.ignored && s.inspectErr == nil {
			continue
		}
		path := output.ScopedPath(p.Scope, s.key)
		hint := s.hint(path, hintContext{onePath: groups[group(s.fileState)] == 1, multipleStores: multiple, connected: !inv.UseDefault}, p.IgnoreFiles)
		if hint != "" && !seen[hint] {
			output.Hint(hint)
			seen[hint] = true
		}
	}
	if len(seen) > 0 {
		output.Say("")
	}
}
