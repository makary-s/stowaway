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
	prefix                      string
	directory, basename, negate bool
}

// Ignore checks a project-relative path. A trailing slash denotes a directory.
type Ignore func(string) (bool, error)

// Rules checks paths against the working copy, optionally treating the
// named parent as absent when previewing removal of a broken link.
type Rules func(key, missing string) (bool, error)

func (rules Rules) Ignored(key string) (bool, error) { return rules(key, "") }

type IgnoreOptions struct {
	IgnoreCase bool
	MatchBytes bool
}

// New reads global rules once. Directory rules are loaded lazily and
// override global patterns in the same project-relative namespace.
func New(root string, files, globalFiles, command []string, opts IgnoreOptions) (Rules, error) {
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
	global, err := readRuleFiles(globalFiles, opts, os.Stat)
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
		cache[""], err = parse(string(out), opts)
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
				list, err := readRules(filepath.Join(root, ruleDir), files, opts)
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
			if ignored(cache, ruleDir, path, directory || i < len(parts)-1, opts) {
				return true, nil
			}
			dir = path
		}
		return false, nil
	}, nil
}

func readRules(dir string, names []string, opts IgnoreOptions) ([]rule, error) {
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
	return readRuleFiles(paths, opts, os.Lstat)
}

// Global dotfiles can be symlinks. Never follow an ignore file symlink
// supplied by a checkout.
func readRuleFiles(paths []string, opts IgnoreOptions, stat func(string) (os.FileInfo, error)) ([]rule, error) {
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
		list, err := parse(string(data), opts)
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

// Git matches bytes and folds only ASCII. Give doublestar one rune per byte
// so that '?' and bracket expressions consume the same input as Git.
func (opts IgnoreOptions) text(text string) string {
	if !opts.MatchBytes {
		if opts.IgnoreCase {
			return strings.ToLower(text)
		}
		return text
	}
	var out strings.Builder
	start := 0
	for i := 0; i < len(text); i++ {
		b := text[i]
		if opts.IgnoreCase && 'A' <= b && b <= 'Z' {
			b += 'a' - 'A'
		} else if b < 128 {
			continue
		}
		out.WriteString(text[start:i])
		out.WriteRune(rune(b))
		start = i + 1
	}
	if start == 0 {
		return text
	}
	out.WriteString(text[start:])
	return out.String()
}

// POSIX classes only have special meaning inside an unescaped bracket expression.
var gitClasses = map[string]string{
	"alnum": "A-Za-z0-9", "alpha": "A-Za-z", "blank": " \t", "cntrl": "\x01-\x1f\x7f",
	"digit": "0-9", "graph": "\\!-~", "lower": "a-z", "print": " -~",
	"punct": "\\!-.:-@[-\x60{-~", "space": " \t\n\r", "upper": "A-Z", "xdigit": "A-Fa-f0-9",
}

func (opts IgnoreOptions) pattern(pattern string) (string, error) {
	fold := opts.MatchBytes && opts.IgnoreCase
	if !strings.ContainsAny(pattern, "[\\") {
		return opts.text(pattern), nil
	}
	var out strings.Builder
	inside, previous := false, -1
	for i := 0; i < len(pattern); i++ {
		b := pattern[i]
		switch {
		case !inside && b == '[':
			inside = true
			previous = -1
			out.WriteByte(b)
			if i+1 < len(pattern) && (pattern[i+1] == '!' || pattern[i+1] == '^') {
				i++
				out.WriteByte(pattern[i])
			}
			if i+1 < len(pattern) && pattern[i+1] == ']' {
				i++
				// A leading ']' can start a range in Git. Escaping it
				// makes doublestar treat it like any other range endpoint.
				out.WriteString("\\]")
				previous = i
			}
		case inside && b == ']':
			inside = false
			out.WriteByte(b)
		case inside && strings.HasPrefix(pattern[i:], "[:"):
			body, _, _ := strings.Cut(pattern[i+2:], "]")
			name, ok := strings.CutSuffix(body, ":")
			if !ok {
				// Without a closing ":]" this '[' is a literal class member.
				out.WriteByte(b)
				previous = i
				continue
			}
			if gitClasses[name] == "" {
				return "", fmt.Errorf("invalid ignore class in %q", pattern)
			}
			out.WriteString(opts.text(gitClasses[name]))
			previous = -1
			i += len(name) + 3
		case inside && b == '-' && previous >= 0 && i+1 < len(pattern) && pattern[i+1] != ']':
			end := i + 1
			if pattern[end] == '\\' && end+1 < len(pattern) {
				end++
			}
			// Git tests both cases against the original range. Lowercasing
			// its endpoints would lose punctuation between 'Z' and 'a'.
			out.WriteString(strings.ReplaceAll(pattern[i:end+1], "/", "\x00"))
			lo, hi := max(pattern[previous], 'A'), min(pattern[end], 'Z')
			if fold && lo <= hi {
				out.WriteByte(lo + ('a' - 'A'))
				out.WriteByte('-')
				out.WriteByte(hi + ('a' - 'A'))
			}
			i, previous = end, -1
		default:
			if b == '\\' && i+1 < len(pattern) {
				if pattern[i+1] != '/' {
					out.WriteByte(b)
				} else if !inside {
					// Unlike **/, Git's **\/ needs at least one component.
					component := pattern[strings.LastIndexByte(pattern[:i], '/')+1 : i]
					if len(component) >= 2 && strings.Trim(component, "*") == "" {
						out.WriteString("/*")
					}
				}
				i++
				b = pattern[i]
			} else if fold && !inside && b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			// Protect slashes in classes until compile splits the components.
			// NUL cannot occur in a path.
			if inside && b == '/' {
				b = 0
			}
			previous = i
			out.WriteByte(b)
		}
	}
	if fold {
		opts.IgnoreCase = false
	}
	return opts.text(out.String()), nil
}

func parse(source string, opts IgnoreOptions) ([]rule, error) {
	var rules []rule
	for line := range strings.SplitSeq(strings.TrimPrefix(source, "\ufeff"), "\n") {
		line, _, _ = strings.Cut(line, "\x00")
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
		if directory && (len(pattern)-len(strings.TrimRight(pattern, "\\")))%2 == 1 {
			// Git strips the trailing slash, leaving a dangling escape.
			continue
		}
		basename := !strings.Contains(pattern, "/")
		pattern = strings.TrimPrefix(pattern, "/")
		if pattern == "" {
			continue
		}
		// Git consumes the literal prefix before matching wildcards. Thus
		// "service**/x" starts with a recursive wildcard after "service",
		// while "serv*ce**/x" has already encountered a wildcard.
		prefix := ""
		if i := strings.IndexAny(pattern, "*?[\\"); i > 0 && strings.HasPrefix(pattern[i:], "**") {
			prefix, pattern = opts.text(pattern[:i]), pattern[i:]
		}
		pattern, err := opts.pattern(pattern)
		if err != nil {
			return nil, err
		}
		// Git treats braces literally and permits wildcards to match dotfiles.
		compiled, err := compile(literalBraces.Replace(pattern), Any, true)
		if err != nil {
			return nil, fmt.Errorf("invalid ignore pattern %q", line)
		}
		rules = append(rules, rule{compiled, prefix, directory, basename, negate})
	}
	return rules, nil
}

func ignored(cache map[string][]rule, dir, path string, isDir bool, opts IgnoreOptions) bool {
	target := opts.text(path)
	name := filepath.Base(target)
	// Evaluate the last rule in the closest file first, in its own directory.
	for ; ; dir = filepath.Dir(dir) {
		if dir == "." {
			dir = ""
		}
		rules := cache[dir]
		relative := target
		if dir != "" {
			relative = opts.text(strings.TrimPrefix(path, dir+"/"))
		}
		for i := len(rules) - 1; i >= 0; i-- {
			r := rules[i]
			if r.directory && !isDir {
				continue
			}
			candidate := relative
			if r.basename {
				candidate = name
			}
			if rest, ok := strings.CutPrefix(candidate, r.prefix); ok && r.pattern.matches(rest) {
				return !r.negate
			}
		}
		if dir == "" {
			return false
		}
	}
}
