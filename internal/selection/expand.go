package selection

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"stowaway/internal/filesystem"
)

type ExpansionError struct {
	Argument string
	Err      error
}

// Expand evaluates every argument before the writer lock is acquired.
// Results are project-relative and sorted even for overlapping patterns.
func Expand(policy filesystem.PathPolicy, root, cwd string, shared, args []string, includeStored bool, storedDirs []string, directories map[string]bool) (keys []string, problems []ExpansionError) {
	prefix, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(prefix) {
		return nil, []ExpansionError{{cwd, errors.New("Current directory is outside the project")}}
	}
	relativeDirs := make(map[string]bool, len(storedDirs))
	for _, key := range storedDirs {
		if rel, err := filepath.Rel(prefix, key); err == nil && filepath.IsLocal(rel) {
			relativeDirs[rel] = true
		}
	}
	selected := map[string]bool{}
	for _, arg := range args {
		directory := strings.HasSuffix(arg, "/")
		if err := policy.Check(prefix); err != nil {
			problems = append(problems, ExpansionError{arg, err})
			continue
		}
		matches, err := expandOne(policy, cwd, shared, arg, includeStored, relativeDirs)
		if err != nil {
			problems = append(problems, ExpansionError{arg, err})
			continue
		}
		for _, local := range matches {
			key := filepath.Join(prefix, local)
			selected[key] = true
			if directory {
				directories[key] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(selected)), problems
}

func expandOne(policy filesystem.PathPolicy, cwd string, shared []string, arg string, includeStored bool, storedDirs map[string]bool) ([]string, error) {
	directory := strings.HasSuffix(arg, "/")
	local := filepath.Clean(arg)
	if filepath.IsAbs(local) {
		var err error
		local, err = filepath.Rel(cwd, local)
		if err != nil {
			return nil, err
		}
	}
	if !filepath.IsLocal(local) || local == "." || strings.ContainsRune(arg, 0) {
		return nil, errors.New("choose a file under this directory or retry from the file’s directory")
	}
	if err := policy.Check(local); err != nil {
		return nil, err
	}
	wildcard := strings.ContainsAny(local, "*?[")
	if wildcard && slices.Contains(strings.Split(arg, "/"), "..") {
		return nil, errors.New("parent traversal in glob")
	}
	// Prefer an exact local or stored path before expanding a glob.
	parts := strings.Split(local, "/")
	path := cwd
	for i, part := range parts {
		path = filepath.Join(path, part)
		entry, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return nil, err
		}
		if i == len(parts)-1 {
			if directory {
				target, e := os.Stat(path)
				if entry.Mode()&os.ModeSymlink != 0 && os.IsNotExist(e) {
					// A broken link can still be checked against the directory record by --prune.
					return []string{local}, nil
				}
				if e != nil {
					return nil, e
				}
				if !target.IsDir() {
					return nil, fmt.Errorf("Expected a directory: %s", path)
				}
			}
			return []string{local}, nil
		}
		if !entry.IsDir() {
			if !wildcard {
				return []string{local}, nil
			}
			return nil, fmt.Errorf("expected a directory: %s", path)
		}
	}
	if !wildcard || storedDirs[local] {
		return []string{local}, nil
	}

	if !directory {
		for _, base := range shared {
			path := filepath.Join(base, local)
			if err := filesystem.CheckDirectories(base, filepath.Dir(path)); err != nil {
				return nil, err
			}
			if info, err := filesystem.Entry(path); err != nil {
				return nil, err
			} else if info != nil && info.Mode().IsRegular() {
				return []string{local}, nil
			}
		}
	}

	matches, err := glob(policy, cwd, "", parts, nil, directory)
	if err != nil {
		return nil, err
	}
	if includeStored && directory {
		for rel := range storedDirs {
			if strings.Count("/"+local, "/.") != strings.Count("/"+rel, "/.") {
				continue
			}
			if ok, _ := doublestar.Match(local, rel); ok {
				matches = append(matches, rel)
			}
		}
	} else if includeStored {
		for _, base := range shared {
			stored, err := glob(policy, base, "", parts, nil, false)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			matches = append(matches, stored...)
		}
	}
	if len(matches) == 0 {
		return nil, errors.New("No files match glob. Check the pattern and include leading dots explicitly.")
	}
	return matches, nil
}

// Validate configured patterns before init offers any integrations.
func ValidatePatterns(patterns []string) error {
	for _, raw := range patterns {
		pattern := strings.TrimSuffix(raw, "/")
		if filesystem.ValidKey(pattern) != nil || !doublestar.ValidatePattern(pattern) {
			return fmt.Errorf("invalid pattern %q in default_links. Use a project-relative path or glob", pattern)
		}
	}
	return nil
}

// Configured scans the current subtree once for recursive filename rules.
// More specific patterns keep the usual glob traversal and its prefix pruning.
func Configured(policy filesystem.PathPolicy, root, scope string, patterns []string, ignore Ignore) ([]string, error) {
	if err := ValidatePatterns(patterns); err != nil {
		return nil, err
	}
	if policy.Check(scope) != nil {
		return nil, nil
	}
	var matches, wildcards []string
	names := map[string]bool{}
	for _, pattern := range patterns {
		pattern, directory := strings.CutSuffix(pattern, "/")
		name, recursive := strings.CutPrefix(pattern, "**/")
		if recursive && !directory && !strings.Contains(name, "/") {
			if strings.ContainsAny(name, "*?[") {
				wildcards = append(wildcards, name)
			} else {
				names[name] = true
			}
			continue
		}
		paths, err := glob(policy, root, scope, strings.Split(pattern, "/"), ignore, directory)
		if err != nil {
			return nil, err
		}
		matches = append(matches, paths...)
	}
	if len(names)+len(wildcards) == 0 || strings.Contains("/"+scope, "/.") {
		return matches, nil
	}
	base := filepath.Join(root, scope)
	err := filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if path != base && policy.Protects(name) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if path != base && name[0] == '.' {
				return filepath.SkipDir
			}
			if path == root {
				return nil
			}
			key, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			skip, err := ignore(key + "/")
			if err != nil {
				return err
			}
			if skip {
				return filepath.SkipDir
			}
			return nil
		}
		if !names[name] && !slices.ContainsFunc(wildcards, func(pattern string) bool {
			if name[0] == '.' && pattern[0] != '.' {
				return false
			}
			ok, _ := doublestar.Match(pattern, name)
			return ok
		}) {
			return nil
		}
		key, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		matches = append(matches, key)
		return nil
	})
	return matches, err
}

func glob(policy filesystem.PathPolicy, cwd, scope string, parts []string, ignore Ignore, directories bool) ([]string, error) {
	type state struct {
		dir   string
		index int
	}
	visited := map[state]bool{}
	var matches []string
	var walk func(string, int) error
	walk = func(dir string, index int) error {
		key := state{dir, index}
		if visited[key] {
			return nil
		}
		visited[key] = true
		segment := parts[index]
		wildcard := strings.ContainsAny(segment, "*?[")
		last := index == len(parts)-1
		recursive := segment == "**"
		if recursive && !last {
			if err := walk(dir, index+1); err != nil {
				return err
			}
		}
		names := []string{segment}
		if scope != "" && (dir == "" || strings.HasPrefix(scope, dir+"/")) {
			remaining := strings.TrimPrefix(scope, dir)
			name, _, _ := strings.Cut(strings.TrimPrefix(remaining, "/"), "/")
			ok, err := doublestar.Match(segment, name)
			if err != nil || !ok || (name[0] == '.' && segment[0] != '.') {
				return err
			}
			names = []string{name}
		} else if wildcard {
			entries, err := os.ReadDir(filepath.Join(cwd, dir))
			if err != nil {
				return err
			}
			names = nil
			for _, entry := range entries {
				if recursive && !last && !entry.IsDir() {
					continue
				}
				name := entry.Name()
				if name[0] == '.' && segment[0] != '.' {
					continue
				}
				ok, err := doublestar.Match(segment, name)
				if err != nil {
					return err
				}
				if ok {
					names = append(names, name)
				}
			}
		}
		for _, name := range names {
			next := filepath.Join(dir, name)
			if policy.Protects(name) {
				if ignore != nil {
					continue
				}
				return policy.Check(next)
			}
			info, err := os.Lstat(filepath.Join(cwd, next))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if last && directories && info.IsDir() && (scope == "" || strings.HasPrefix(next, scope+"/")) {
				matches = append(matches, next+"/")
			}
			if info.IsDir() && (recursive || !last) {
				// Automatic discovery may enter an ignored directory only by name.
				if ignore != nil && wildcard {
					skip, err := ignore(next + "/")
					if err != nil {
						return err
					}
					if skip {
						continue
					}
				}
				j := index + 1
				if recursive {
					j = index
				}
				if err := walk(next, j); err != nil {
					return err
				}
			} else if last && !directories && !info.IsDir() {
				if info.Mode()&os.ModeSymlink != 0 {
					if target, e := os.Stat(filepath.Join(cwd, next)); e == nil && target.IsDir() {
						continue
					}
				}
				matches = append(matches, next)
			}
		}
		return nil
	}
	if err := walk("", 0); err != nil {
		return nil, err
	}
	return matches, nil
}
