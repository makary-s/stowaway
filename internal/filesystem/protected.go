package filesystem

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

var ErrProtected = errors.New("protected metadata")

// PathPolicy extends the storage-wide safeguards for one working copy.
// A zero value keeps the baseline when cloning a store across projects.
type PathPolicy []string

func (p PathPolicy) Protects(name string) bool {
	if strings.EqualFold(name, ".git") || strings.EqualFold(name, ".stowaway") {
		return true
	}
	for _, extra := range p {
		if strings.EqualFold(name, extra) {
			return true
		}
	}
	return false
}

func (p PathPolicy) Check(key string) error {
	for name := range strings.SplitSeq(key, "/") {
		if p.Protects(name) {
			return fmt.Errorf("Cannot share %w %q in %q.", ErrProtected, name, key)
		}
	}
	return nil
}

// CheckTree inspects names only, so status and shell reminders never read file
// contents. Writers enforce the same policy again during the actual copy.
func (p PathPolicy) CheckTree(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(key string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p.Protects(entry.Name()) {
			return fmt.Errorf("Cannot share a folder containing %w at %q.", ErrProtected, key)
		}
		return nil
	})
}
