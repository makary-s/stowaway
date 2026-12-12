package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const hookBegin = "# >>> stowaway shell-hook >>>"
const hookEnd = "# <<< stowaway shell-hook <<<"

func shellHook(mode, script string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	rc := filepath.Join(home, ".bashrc")
	target := rc
	permissions := os.FileMode(0600)
	previous := ""
	info, err := entry(rc)
	if err != nil {
		return err
	}
	if info != nil {
		target, err = filepath.EvalSymlinks(rc)
		if err != nil {
			return err
		}
		info, err = os.Stat(target)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("Expected a regular Bash startup file: %s", shortPath(rc))
		}
		permissions = info.Mode().Perm()
		data, err := os.ReadFile(target)
		if err != nil {
			return err
		}
		previous = string(data)
	}

	lines := strings.Split(previous, "\n")
	start, end := slices.Index(lines, hookBegin), slices.Index(lines, hookEnd)
	if start != end && (start < 0 || end < start || slices.Contains(lines[start+1:], hookBegin) || slices.Contains(lines[end+1:], hookEnd)) {
		return fmt.Errorf("Incomplete or duplicate stowaway shell-hook markers in %s", shortPath(rc))
	}
	state := "disabled"
	if start >= 0 {
		state = "enabled"
	}
	if mode == "" {
		say("Bash hook: " + state)
		say("Startup file: " + shortPath(rc))
		say("")
		say("Usage: stowaway shell-hook [--on|--off]")
		say("  --on   Enable the hook for new interactive Bash sessions.")
		say("  --off  Remove the managed hook.")
		return nil
	}
	block := hookBegin + "\nif [[ $- == *i* ]]; then\n" + strings.TrimRight(script, " \r\n\t") + "\nfi\n" + hookEnd
	next := previous
	action := "disabled"
	switch mode {
	case "--on":
		if start >= 0 {
			next = strings.Join(slices.Replace(lines, start, end+1, block), "\n")
			action = "updated"
		} else {
			if next != "" && !strings.HasSuffix(next, "\n") {
				next += "\n"
			}
			next += block + "\n"
			action = "enabled"
		}
	case "--off":
		if start >= 0 {
			next = strings.Join(slices.Delete(lines, start, end+1), "\n")
		}
	default:
		return fmt.Errorf("Unknown shell-hook option: %s", mode)
	}

	if previous == next {
		say("Bash hook already " + state + ".")
		return nil
	}

	tmp, err := os.MkdirTemp(filepath.Dir(target), ".stowaway-hook-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "bashrc")
	if err := os.WriteFile(file, []byte(next), 0600); err != nil {
		return err
	}
	if err := os.Chmod(file, permissions); err != nil {
		return err
	}
	if err := os.Rename(file, target); err != nil {
		return err
	}
	say("Bash hook " + action + " in " + shortPath(rc) + ".")
	say("Applies to new interactive Bash sessions.")
	return nil
}
