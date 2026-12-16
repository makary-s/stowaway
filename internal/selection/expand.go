package selection

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

type ExpansionError struct {
	Argument string
	Err      error
}

// Candidate pairs a project-relative key with its selected kind.
type Candidate struct {
	Path string
	Kind Kind
}

// Selector resolves arguments relative to Scope. Known contains independent
// keys only. A shared directory never supplies its children to a glob.
type Selector struct {
	Root, Scope string
	Known       map[string]Kind
	// Shared directories outside Known (other stores and scope ancestors)
	// also block descent, but cannot supply --use-shared matches.
	Boundaries map[string]bool
	// If set, glob selection is limited to these confirmed broken links.
	// Their last known kinds come from storage, never from os.Stat.
	Prunable map[string]Kind
}

// Path normalizes one argument without interpreting glob characters.
func Path(root, scope, arg string) (string, error) {
	if arg == "" {
		return "", errors.New("Expected a file path.")
	}
	// Cleaning link/../file before checking its parents can select a different file.
	if slices.Contains(strings.Split(arg, "/"), "..") {
		return "", errors.New("Choose a path without '..' components.")
	}
	local := filepath.Clean(arg)
	if filepath.IsAbs(local) {
		var err error
		local, err = filepath.Rel(filepath.Join(root, scope), local)
		if err != nil {
			return "", err
		}
	}
	if !filepath.IsLocal(local) || local == "." || strings.ContainsRune(arg, 0) {
		return "", errors.New("Choose a file under the current directory or retry from the file’s directory.")
	}
	key := filepath.Join(scope, local)
	if !filepath.IsLocal(key) {
		return "", errors.New("Expected a file inside the project.")
	}
	return key, nil
}

func (s Selector) relative(key string) (string, bool) {
	if s.Scope == "" {
		return key, true
	}
	return strings.CutPrefix(key, s.Scope+"/")
}

// An exact name wins before checking its kind or parsing glob syntax.
// Missing exact paths are left for the command to explain or restore.
func (s Selector) resolve(arg, key string, literal bool) (*pattern, error) {
	if literal || !HasGlob(arg) {
		return nil, nil
	}
	local, _ := s.relative(key)
	if !HasGlob(local) || s.Known[key] != 0 {
		return nil, nil
	}
	path, err := filesystem.CheckedPath(s.Root, key, false)
	if err != nil {
		return nil, err
	}
	if info, err := filesystem.Entry(path); err != nil || info != nil {
		return nil, err
	}
	kind := File
	if strings.HasSuffix(arg, "/") {
		kind = Directory
	}
	return compile(local, kind, false)
}

func (s Selector) inventory(p *pattern, kind Kind, entries map[string]Kind) []Candidate {
	var matches []Candidate
	for key, actual := range entries {
		if local, ok := s.relative(key); ok && actual&kind != 0 && p.matches(local) {
			matches = append(matches, Candidate{key, actual})
		}
	}
	return matches
}

// Expand evaluates the entire batch before locking. Results are sorted and
// unique. Stored names disambiguate exact paths even for local-only globs.
func (s Selector) Expand(policy filesystem.PathPolicy, args []string, literal, includeStored bool) ([]Candidate, []ExpansionError) {
	selected := map[string]Kind{}
	var problems []ExpansionError
	for _, arg := range args {
		matches, err := s.expandOne(policy, arg, literal, includeStored)
		if err != nil {
			problems = append(problems, ExpansionError{arg, err})
			continue
		}
		for _, match := range matches {
			if prev, ok := selected[match.Path]; ok {
				match.Kind &= prev
				if match.Kind == 0 && prev != 0 {
					problems = append(problems, ExpansionError{arg, fmt.Errorf("Selected %q as both a file and a directory", match.Path)})
				}
			}
			selected[match.Path] = match.Kind
		}
	}
	var result []Candidate
	for _, key := range slices.Sorted(maps.Keys(selected)) {
		if selected[key] != 0 {
			result = append(result, Candidate{key, selected[key]})
		}
	}
	return result, problems
}

func (s Selector) expandOne(policy filesystem.PathPolicy, arg string, literal, includeStored bool) ([]Candidate, error) {
	key, err := Path(s.Root, s.Scope, arg)
	if err != nil {
		return nil, err
	}
	if !literal {
		if err := policy.Check(key); err != nil {
			return nil, err
		}
	}
	p, err := s.resolve(arg, key, literal)
	if err != nil {
		return nil, err
	}
	if p == nil {
		kind := Any
		if strings.HasSuffix(arg, "/") {
			kind = Directory
		}
		return []Candidate{{key, kind}}, nil
	}

	var matches []Candidate
	if s.Prunable != nil {
		matches = s.inventory(p, p.kind, s.Prunable)
	} else {
		tree := walker{root: s.Root, policy: policy}
		if includeStored {
			tree.shared = func(dir string) bool { return s.Known[dir] == Directory || s.Boundaries[dir] }
		}
		if err := tree.walk(s.Scope, "", patterns{p}); err != nil {
			return nil, err
		}
		matches = tree.found
		if includeStored {
			matches = append(matches, s.inventory(p, p.kind, s.Known)...)
		}
	}
	if len(matches) == 0 {
		return nil, errors.New("No files match glob. Check the pattern and include leading dots explicitly.")
	}
	return matches, nil
}

// Inspect expands globs and directory prefixes over known keys. Unknown
// explicit paths are retained for status and diff to explain.
func (s Selector) Inspect(args []string, literal bool) (keys []string, explicit map[string]bool, err error) {
	if len(args) == 0 {
		args, literal = []string{"."}, false
	}
	selected := map[string]bool{}
	explicit = map[string]bool{}
	for _, arg := range args {
		if !literal && arg != "" && !strings.Contains(arg, "..") && filepath.Clean(arg) == "." {
			for key := range s.Known {
				if _, ok := s.relative(key); ok {
					selected[key] = true
				}
			}
			continue
		}
		key, err := Path(s.Root, s.Scope, arg)
		if err != nil {
			return nil, nil, err
		}
		p, err := s.resolve(arg, key, literal)
		if err != nil {
			return nil, nil, err
		}
		if p != nil {
			matches := s.inventory(p, Any, s.Known)
			if len(matches) > 0 {
				for _, match := range matches {
					selected[match.Path] = true
				}
				continue
			}
			// Brackets can be literal parts of a missing path.
			local, _ := s.relative(key)
			if strings.ContainsAny(local, "*?") {
				return nil, nil, fmt.Errorf("No known files match %q. Check the pattern and include leading dots explicitly.", arg)
			}
		}
		if !literal && s.Known[key] == 0 {
			path, err := filesystem.CheckedPath(s.Root, key, false)
			if err != nil {
				return nil, nil, err
			}
			info, err := filesystem.Entry(path)
			if err != nil {
				return nil, nil, err
			}
			if info == nil || info.IsDir() {
				found := false
				for name := range s.Known {
					if strings.HasPrefix(name, key+"/") {
						selected[name], found = true, true
					}
				}
				if found {
					continue
				}
			}
		}
		selected[key], explicit[key] = true, true
	}
	return slices.Sorted(maps.Keys(selected)), explicit, nil
}
