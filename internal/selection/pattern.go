package selection

import (
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Kind constrains a selection. An exact path without a slash accepts either kind.
type Kind uint8

const (
	File Kind = 1 << iota
	Directory
	Any = File | Directory
)

// A pattern is a chain of components. A suffix can be active at several depths.
type pattern struct {
	text             string
	wildcard, hidden bool
	kind             Kind
	next             *pattern
}

func compile(raw string, kind Kind, ignore bool) (*pattern, error) {
	var head *pattern
	tail := &head
	for part := range strings.SplitSeq(raw, "/") {
		if ignore {
			part = strings.ReplaceAll(part, "\x00", "/")
		}
		// In ignore rules a longer run has the same meaning as two stars.
		// doublestar otherwise requires a nonempty match for a trailing "***".
		if ignore && strings.HasSuffix(part, "***") {
			part = strings.TrimRight(part, "*") + "**"
		}
		if !doublestar.ValidatePattern(part) {
			return nil, doublestar.ErrBadPattern
		}
		*tail = &pattern{
			text: part, kind: kind,
			wildcard: ignore || HasGlob(part),
			hidden:   ignore || strings.HasPrefix(part, "."),
		}
		tail = &(*tail).next
	}
	return head, nil
}

func HasGlob(s string) bool { return strings.ContainsAny(s, "*?[") }

func (p *pattern) accepts(name string, namedOnly bool) bool {
	if !p.wildcard {
		return p.text == name
	}
	if namedOnly || !p.hidden && strings.HasPrefix(name, ".") {
		return false
	}
	return p.text == "**" || doublestar.MatchUnvalidated(p.text, name)
}

type patterns []*pattern

// step consumes exactly one name. Only ** can stay active for the next
// component. Skipping ** before consumption lets **/x match x, while a
// terminal ** still needs a descendant. A nil buffer skips collecting tails.
func (active patterns) step(name string, tails patterns, namedOnly bool) (Kind, patterns) {
	var matched Kind
	for _, p := range active {
		for ; p != nil; p = p.next {
			recursive := p.text == "**"
			if p.accepts(name, namedOnly) {
				if p.next == nil {
					matched |= p.kind
				}
				tail := p.next
				if recursive {
					tail = p
				}
				if tails != nil && tail != nil && (tail.text != "**" || !slices.Contains(tails, tail)) {
					tails = append(tails, tail)
				}
			}
			if !recursive {
				break
			}
		}
	}
	return matched, tails
}

func (p *pattern) matches(path string) bool {
	active, next := patterns{p}, make(patterns, 0, 4)
	for {
		name, rest, more := strings.Cut(path, "/")
		if !more {
			matched, _ := active.step(name, nil, false)
			return matched != 0
		}
		_, next = active.step(name, next[:0], false)
		if len(next) == 0 {
			return false
		}
		active, next, path = next, active, rest
	}
}
