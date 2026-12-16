package status

import (
	"errors"
	"path/filepath"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

type jsonFile struct {
	Kind           string             `json:"kind"`
	Path           string             `json:"path"`
	Type           string             `json:"type"`
	NeedsAttention bool               `json:"needsAttention"`
	Ignored        bool               `json:"ignored"`
	Stored         bool               `json:"stored"`
	TrackedBy      string             `json:"trackedBy,omitempty"`
	Store          string             `json:"store,omitempty"`
	ImportVersion  string             `json:"importVersion,omitempty"`
	Target         string             `json:"target,omitempty"`
	Actions        []string           `json:"actions"`
	Error          *execution.Problem `json:"error,omitempty"`
}

// Only advertise operations that can use the current scope's store. This is
// a hint for clients. Writers still inspect every path under the storage lock.
func (s fileStatus) actions(store string, useDefault bool) []string {
	actions := []string{}
	if s.kind == linkedFile {
		if errors.Is(s.inspectErr, filesystem.ErrProtected) {
			return []string{"unlink"}
		}
		return []string{"unlink", "unlinkKeep"}
	}
	if s.inspectErr != nil || s.trackedBy != "" {
		return actions
	}
	if s.kind == externalLink || s.kind == brokenLink {
		actions = append(actions, "revealTarget")
	}
	if store == "" || s.owner == "" || (s.owner != store && !useDefault) {
		return actions
	}
	if s.kind == obsoleteLink {
		return []string{"prune"}
	}
	if !s.ignored {
		return actions
	}
	switch s.kind {
	case missing:
		if s.stored {
			return []string{"restore"}
		}
	case externalLink, regularFile:
		if s.stored {
			return append(actions, "compare", "useLocal", "useShared")
		}
		if s.kind == externalLink {
			return append(actions, "importLocal")
		}
		return []string{"link"}
	}
	return actions
}

func writeJSON(p *worktree.Tree, inv *inventory, files []fileStatus) error {
	store := ""
	if len(inv.Visible) == 1 {
		store = inv.Visible[0]
	}
	items := make([]jsonFile, 0, len(files))
	for _, s := range files {
		var version string
		if s.kind == externalLink && !s.stored && s.ignored && s.trackedBy == "" && s.inspectErr == nil {
			source, err := filepath.EvalSymlinks(filepath.Join(p.Root, s.key))
			if err != nil {
				s.inspectErr = err
			} else {
				version = execution.ImportVersion(s.target, source)
			}
		}
		kind := "file"
		if s.unknownKind {
			kind = "unknown"
		} else if s.tree {
			kind = "directory"
		}
		items = append(items, jsonFile{Kind: kind,
			ImportVersion: version,
			Path:          output.ScopedPath(p.Scope, s.key), Type: s.kind.statusType(), NeedsAttention: s.category() == needsAttention,
			Ignored: s.ignored, TrackedBy: s.trackedBy, Stored: s.stored || s.kind == linkedFile, Store: s.owner, Target: s.target,
			Actions: s.actions(store, inv.UseDefault), Error: execution.ProblemFor(s.inspectErr),
		})
	}
	reply := map[string]any{
		"schemaVersion": 1, "project": map[string]string{"id": p.Project, "root": p.Root, "scope": p.Scope},
		"store": store, "stores": inv.Visible, "files": items,
	}
	if err := p.Storage.CheckHistory(); err != nil {
		reply["error"] = execution.ProblemFor(err)
	}
	return execution.WriteJSON(reply)
}
