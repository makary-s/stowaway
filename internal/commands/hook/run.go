package hook

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
)

const hookBegin = "# >>> stowaway shell-hook >>>"
const hookEnd = "# <<< stowaway shell-hook <<<"

func run(mode, script string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	rc := filepath.Join(home, ".bashrc")
	target := rc
	permissions := os.FileMode(0600)
	previous := ""
	info, err := filesystem.Entry(rc)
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
			return fmt.Errorf("Expected a regular Bash startup file: %s", output.ShortPath(rc))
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
		return fmt.Errorf("Incomplete or duplicate %s markers in %s", output.ErrorCode("stowaway shell-hook"), output.ErrorCode(output.ShortPath(rc)))
	}
	state := "disabled"
	if start >= 0 {
		state = "enabled"
	}
	if mode == "" {
		output.Field("Bash hook", state)
		output.Detail("Startup file: " + output.Code(output.ShortPath(rc)))
		if start >= 0 {
			output.Hint("To turn off missing file reminders, run\nstowaway shell-hook --off")
		} else {
			output.Hint("To get missing file reminders, run\nstowaway shell-hook --on")
		}
		return nil
	}
	block := hookBegin + "\nif [[ $- == *i* ]]; then\n" + strings.TrimRight(script, " \r\n\t") + "\nfi\n" + hookEnd
	next := previous
	action := "disabled"
	switch mode {
	case "--on":
		// Editors such as ble.sh capture PROMPT_COMMAND and draw the first
		// prompt during startup. Register before they take over the terminal.
		if start >= 0 {
			next = strings.Join(slices.Delete(lines, start, end+1), "\n")
			action = "updated"
		} else {
			action = "enabled"
		}
		next = block + "\n" + next
	case "--off":
		if start >= 0 {
			next = strings.Join(slices.Delete(lines, start, end+1), "\n")
		}
	default:
		return fmt.Errorf("Unknown shell-hook option: %s", mode)
	}

	if previous == next {
		output.Result("Bash hook already "+state+".", output.NeutralMarker)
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
	output.Result("Bash hook "+action+" in "+output.Code(output.ShortPath(rc))+".", output.SuccessMarker)
	output.Say("Applies to new interactive Bash sessions.")
	return nil
}
