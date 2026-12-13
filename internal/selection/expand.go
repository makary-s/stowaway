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

// Expand evaluates every argument before the writer lock is acquired.
// Results are project-relative and sorted even for overlapping patterns.
func Expand(root, cwd, shared string, args []string, includeStored bool) (keys, problems []string) {
	prefix, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(prefix) {
		return nil, []string{"Current directory is outside the project"}
	}
	selected := map[string]bool{}
	for _, arg := range args {
		matches, err := expandOne(cwd, shared, arg, includeStored)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", arg, err))
			continue
		}
		for _, local := range matches {
			selected[filepath.Join(prefix, local)] = true
		}
	}
	return slices.Sorted(maps.Keys(selected)), problems
}

func expandOne(cwd, shared, arg string, includeStored bool) ([]string, error) {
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
	wildcard := strings.ContainsAny(local, "*?[")
	if wildcard && slices.Contains(strings.Split(arg, "/"), "..") {
		return nil, errors.New("parent traversal in glob")
	}
	// Prefer a literal file, including filenames containing glob metacharacters.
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
			return []string{local}, nil
		}
		if !entry.IsDir() {
			return nil, fmt.Errorf("expected a directory: %s", path)
		}
	}
	if !wildcard {
		return []string{local}, nil
	}

	if shared != "" {
		if err := filesystem.CheckDirectories(shared, filepath.Dir(filepath.Join(shared, local))); err != nil {
			return nil, err
		}
		if info, err := filesystem.Entry(filepath.Join(shared, local)); err != nil {
			return nil, err
		} else if info != nil && info.Mode().IsRegular() {
			return []string{local}, nil
		}
	}

	matches, err := glob(cwd, parts)
	if err != nil {
		return nil, err
	}
	if includeStored && shared != "" {
		stored, err := glob(shared, parts)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		matches = append(matches, stored...)
	}
	if len(matches) == 0 {
		return nil, errors.New("No files match glob. Check the pattern and include leading dots explicitly.")
	}
	return matches, nil
}

func glob(cwd string, parts []string) ([]string, error) {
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
		last := index == len(parts)-1
		recursive := segment == "**"
		if recursive && !last {
			if err := walk(dir, index+1); err != nil {
				return err
			}
		}
		names := []string{segment}
		if strings.ContainsAny(segment, "*?[") {
			entries, err := os.ReadDir(filepath.Join(cwd, dir))
			if err != nil {
				return err
			}
			names = nil
			for _, entry := range entries {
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
			info, err := os.Lstat(filepath.Join(cwd, next))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if info.IsDir() && (recursive || !last) {
				j := index + 1
				if recursive {
					j = index
				}
				if err := walk(next, j); err != nil {
					return err
				}
			} else if last {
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
