// Package selection selects files in a working copy. Glob selection and permission
// to manage a file are independent, even when both use wildcard patterns.
package selection

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type rule struct {
	pattern                     *pattern
	directory, basename, negate bool
}

// Ignore checks a project-relative path. A trailing slash denotes a directory.
type Ignore func(string) (bool, error)

// Rules checks paths against the working copy, optionally treating the
// named parent as absent when previewing removal of a broken link.
type Rules func(key, missing string) (bool, error)

func (rules Rules) Ignored(key string) (bool, error) { return rules(key, "") }

// New reads global rules once. Directory rules are loaded lazily and
// override global patterns in the same project-relative namespace.
func New(root string, files, globalFiles, command []string, fold bool) (Rules, error) {
	if globalFiles != nil && files == nil {
		return nil, errors.New("ignore.globalFiles requires ignore.files")
	}
	if files == nil && command == nil {
		return func(string, string) (bool, error) { return false, nil }, nil
	}
	if files != nil && command != nil {
		return nil, errors.New("choose exactly one of ignore.files and ignore.command")
	}
	for key, items := range map[string][]string{"files": files, "command": command} {
		if items == nil {
			continue
		}
		if len(items) == 0 {
			return nil, fmt.Errorf("ignore.%s requires a nonempty list", key)
		}
		for _, s := range items {
			if s == "" || strings.ContainsRune(s, 0) {
				return nil, fmt.Errorf("invalid ignore.%s entry", key)
			}
		}
	}
	for _, name := range files {
		if name == "." || name == ".." || strings.Contains(name, "/") {
			return nil, fmt.Errorf("ignore.files entries must be file names: %s", name)
		}
	}
	global, err := readRuleFiles(globalFiles, fold, os.Stat)
	if err != nil {
		return nil, err
	}
	cache := map[string][]rule{}
	if command != nil {
		cmd := exec.Command(command[0], command[1:]...)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("ignore.command failed: %w", err)
		}
		cache[""], err = parse(string(out), fold)
		if err != nil {
			return nil, fmt.Errorf("ignore.command: %w", err)
		}
	}

	return func(key, missing string) (bool, error) {
		key, directory := strings.CutSuffix(key, "/")
		if !filepath.IsLocal(key) || key == "." || filepath.Clean(key) != key {
			return false, fmt.Errorf("invalid project path: %q", key)
		}
		parts := strings.Split(key, "/")
		dir := ""
		ruleDir := ""
		for i, name := range parts {
			if missing == "" || dir != missing && !strings.HasPrefix(dir, missing+"/") {
				ruleDir = dir
			}
			if _, ok := cache[ruleDir]; !ok && files != nil {
				list, err := readRules(filepath.Join(root, ruleDir), files, fold)
				if err != nil {
					return false, err
				}
				if ruleDir == "" {
					list = append(global, list...)
				}
				cache[ruleDir] = list
			}
			path := filepath.Join(dir, name)
			// Excluded parents stop traversal before any rules inside them can apply.
			if ignored(cache, ruleDir, path, directory || i < len(parts)-1, fold) {
				return true, nil
			}
			dir = path
		}
		return false, nil
	}, nil
}

func readRules(dir string, names []string, fold bool) ([]rule, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("expected an ordinary directory: %s", dir)
	}
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(dir, name)
	}
	return readRuleFiles(paths, fold, os.Lstat)
}

// Global dotfiles can be symlinks. Never follow an ignore file symlink
// supplied by a checkout.
func readRuleFiles(paths []string, fold bool, stat func(string) (os.FileInfo, error)) ([]rule, error) {
	var result []rule
	for _, path := range paths {
		info, err := stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected an ordinary ignore file: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		list, err := parse(string(data), fold)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		result = append(result, list...)
	}
	return result, nil
}

var literalBraces = strings.NewReplacer(
	`\\`, `\\`, `\{`, `\{`, `\}`, `\}`, "{", `\{`, "}", `\}`,
)

func parse(source string, fold bool) ([]rule, error) {
	var rules []rule
	for line := range strings.SplitSeq(strings.TrimPrefix(source, "\ufeff"), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "#") {
			continue
		}
		for strings.HasSuffix(line, " ") {
			prefix := line[:len(line)-1]
			if (len(prefix)-len(strings.TrimRight(prefix, "\\")))%2 == 1 {
				break
			}
			line = prefix
		}
		pattern, negate := strings.CutPrefix(line, "!")
		pattern, directory := strings.CutSuffix(pattern, "/")
		basename := !strings.Contains(pattern, "/")
		pattern = strings.TrimPrefix(pattern, "/")
		if pattern == "" {
			continue
		}
		if fold {
			pattern = strings.ToLower(pattern)
		}
		// Git treats braces literally and permits wildcards to match dotfiles.
		compiled, err := compile(literalBraces.Replace(pattern), Any, true)
		if err != nil {
			return nil, fmt.Errorf("invalid ignore pattern %q", line)
		}
		rules = append(rules, rule{compiled, directory, basename, negate})
	}
	return rules, nil
}

func ignored(cache map[string][]rule, dir, path string, isDir, fold bool) bool {
	name := filepath.Base(path)
	target := path
	if fold {
		name = strings.ToLower(name)
		target = strings.ToLower(target)
	}
	// Evaluate the last rule in the closest file first, in its own directory.
	for ; ; dir = filepath.Dir(dir) {
		if dir == "." {
			dir = ""
		}
		rules := cache[dir]
		for i := len(rules) - 1; i >= 0; i-- {
			r := rules[i]
			if r.directory && !isDir {
				continue
			}
			candidate := target
			if r.basename {
				candidate = name
			} else if dir != "" {
				candidate = strings.TrimPrefix(path, dir+"/")
				if fold {
					candidate = strings.ToLower(candidate)
				}
			}
			if r.pattern.matches(candidate) {
				return !r.negate
			}
		}
		if dir == "" {
			return false
		}
	}
}
