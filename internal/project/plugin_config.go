package project

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"stowaway/internal/filesystem"
)

// Change only the selected entry. Re-encoding the document would also rewrite
// comments, indentation and quoting in the user's other settings.
func editPlugins(data []byte, before, after []string) ([]byte, error) {
	if slices.Equal(before, after) {
		return data, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	nl := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		nl = "\r\n"
	}
	lines := strings.Split(string(data), nl)
	var key, seq *yaml.Node
	if len(doc.Content) > 0 {
		root := doc.Content[0]
		for i := 0; i < len(root.Content); i += 2 {
			if root.Content[i].Value == "plugins" {
				key, seq = root.Content[i], root.Content[i+1]
				break
			}
		}
	}
	unsafe := errors.New("Cannot safely edit the plugins list. Use a simple YAML list under plugins in stowaway.yaml.")
	encodedNames := make([]string, len(after))
	for i, name := range after {
		encoded, err := yaml.Marshal(name)
		if err != nil {
			return nil, err
		}
		encodedNames[i] = strings.TrimSpace(string(encoded))
	}
	if seq == nil {
		field := "plugins: [" + strings.Join(encodedNames, ", ") + "]"
		if len(doc.Content) > 0 && doc.Content[0].Style&yaml.FlowStyle != 0 {
			i := doc.Content[0].Line - 1
			if len(doc.Content[0].Content) > 0 {
				field += ", "
			}
			lines[i] = strings.Replace(lines[i], "{", "{"+field, 1)
		} else {
			i := 0
			if len(doc.Content) > 0 {
				i = doc.Content[0].Line - 1
			}
			lines = slices.Insert(lines, i, field)
		}
	} else if seq.Kind != yaml.SequenceNode || seq.Anchor != "" {
		return nil, unsafe
	} else if seq.Style&yaml.FlowStyle != 0 {
		i := seq.Line - 1
		line := []rune(lines[i])
		start := seq.Column - 1
		if start >= len(line) || line[start] != '[' {
			return nil, unsafe
		}
		end := strings.Index(string(line[start:]), "]")
		if end < 0 {
			return nil, unsafe
		}
		for j, name := range after {
			if k := slices.Index(before, name); k >= 0 {
				encoded, err := yaml.Marshal(seq.Content[k])
				if err != nil {
					return nil, err
				}
				encodedNames[j] = strings.TrimSpace(string(encoded))
			}
		}
		lines[i] = string(line[:start+1]) + strings.Join(encodedNames, ", ") + string(line[start+end:])
	} else {
		if len(before) == 0 {
			return nil, unsafe
		}
		if len(after) > len(before) {
			last := seq.Content[len(before)-1]
			lines = slices.Insert(lines, last.Line, strings.Repeat(" ", seq.Column-1)+"- "+encodedNames[len(after)-1])
		} else {
			for j, name := range before {
				if slices.Contains(after, name) {
					continue
				}
				i := seq.Content[j].Line - 1
				if !strings.HasPrefix(strings.TrimSpace(lines[i]), "- ") {
					return nil, unsafe
				}
				if _, comment, ok := strings.Cut(lines[i], "#"); ok {
					lines[i] = strings.Repeat(" ", seq.Column-1) + "#" + comment
				} else {
					lines = slices.Delete(lines, i, i+1)
				}
				if len(after) == 0 {
					k := key.Line - 1
					lines[k] = strings.Replace(lines[k], ":", ": []", 1)
				}
				break
			}
		}
	}
	result := []byte(strings.Join(lines, nl))
	cfg, err := parseConfig(result)
	if err != nil || !slices.Equal(cfg.Plugins, after) {
		return nil, unsafe
	}
	return result, nil
}

// Stage the edit next to the real config so a symlink to dotfiles stays intact.
func savePlugins(path string, original, updated []byte) error {
	if bytes.Equal(original, updated) {
		return nil
	}
	target, err := filesystem.Canonical(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(target), ".plugins-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(updated)
	if err = f.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	if original == nil {
		return os.Link(f.Name(), target)
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return fmt.Errorf("%s changed. Retry the command.", path)
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if err = os.Chmod(f.Name(), info.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(f.Name(), target)
}
