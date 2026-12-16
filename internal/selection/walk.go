package selection

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

// ValidatePatterns checks default_links before init offers any integrations.
func ValidatePatterns(raw []string) error {
	_, err := configuredPatterns(raw)
	return err
}

func configuredPatterns(raw []string) (patterns, error) {
	var result patterns
	for _, value := range raw {
		path, dir := strings.CutSuffix(value, "/")
		kind := File
		if dir {
			kind = Directory
		}
		p, err := compile(path, kind, false)
		if err != nil || filesystem.ValidKey(path) != nil {
			return nil, fmt.Errorf("invalid pattern %q in default_links. Use a project-relative path or glob", path)
		}
		result = append(result, p)
	}
	return result, nil
}

// Configured matches project-relative patterns strictly below scope, even
// when a working copy contains a file whose name looks like a pattern.
func Configured(policy filesystem.PathPolicy, root, scope string, raw []string, ignore Ignore) ([]Candidate, error) {
	if scope != "" {
		if err := filesystem.ValidKey(scope); err != nil {
			return nil, err
		}
	}
	active, err := configuredPatterns(raw)
	if err != nil || policy.Check(scope) != nil {
		return nil, err
	}
	tree := walker{root: root, policy: policy, ignore: ignore}
	if err := tree.walk("", scope, active); err != nil {
		return nil, err
	}
	slices.SortFunc(tree.found, func(a, b Candidate) int { return strings.Compare(a.Path, b.Path) })
	return tree.found, nil
}

type walker struct {
	root   string
	policy filesystem.PathPolicy
	ignore Ignore
	shared func(string) bool
	found  []Candidate
}

// Follow the prefix to scope, then read each reachable directory once.
// Compare actual entry names even on case-insensitive filesystems.
func (w *walker) walk(dir, scope string, active patterns) error {
	// A detached shared directory is still a single stored object. Its
	// local children must not leak into --use-shared glob results.
	if len(active) == 0 || w.shared != nil && w.shared(dir) {
		return nil
	}
	name, below, _ := strings.Cut(scope, "/")
	var entries []os.DirEntry
	if name != "" {
		info, err := filesystem.Entry(filepath.Join(w.root, dir, name))
		if err != nil || info == nil {
			return err
		}
		entries = []os.DirEntry{fs.FileInfoToDirEntry(info)}
	} else {
		var err error
		entries, err = os.ReadDir(filepath.Join(w.root, dir))
		if err != nil {
			return err
		}
	}

	buf := make(patterns, 0, len(active))
	for _, entry := range entries {
		name := entry.Name()
		var tails patterns
		kind := File
		if entry.IsDir() {
			kind = Directory
			tails = buf[:0]
		}
		matched, tails := active.step(name, tails, false)
		if matched == 0 && len(tails) == 0 {
			continue
		}
		key := filepath.Join(dir, name)
		if w.policy.Protects(name) {
			if w.ignore != nil {
				continue
			}
			return w.policy.Check(key)
		}
		if scope == "" && matched&kind != 0 {
			if entry.Type()&os.ModeSymlink != 0 {
				if target, err := os.Stat(filepath.Join(w.root, key)); err == nil && target.IsDir() {
					continue
				}
			}
			w.found = append(w.found, Candidate{key, kind})
		}
		if len(tails) == 0 {
			continue
		}
		if w.ignore != nil {
			skip, err := w.ignore(key + "/")
			if err != nil {
				return err
			}
			if skip {
				// An ignored directory can still be entered by name. Do not
				// carry unrelated recursive rules along that explicit branch.
				_, tails = active.step(name, tails[:0], true)
			}
		}
		if err := w.walk(key, below, tails); err != nil {
			return err
		}
	}
	return nil
}
