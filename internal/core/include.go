package core

import (
	"fmt"
	"path/filepath"
	"strings"
)

type rule struct {
	pattern                     *pattern
	directory, basename, negate bool
}
type IgnoreOptions struct {
	IgnoreCase bool
	MatchBytes bool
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
		pattern, err := opts.pattern(pattern)
		if err != nil {
			return nil, err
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
			if r.pattern.matches(candidate) {
				return !r.negate
			}
		}
		if dir == "" {
			return false
		}
	}
}
