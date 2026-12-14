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

type startup struct {
	rc, target, previous string
	permissions          os.FileMode
	lines                []string
	start, end           int
}

func readStartup() (startup, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return startup{}, err
	}
	rc := filepath.Join(home, ".bashrc")
	target := rc
	permissions := os.FileMode(0600)
	previous := ""
	info, err := filesystem.Entry(rc)
	if err != nil {
		return startup{}, err
	}
	if info != nil {
		target, err = filepath.EvalSymlinks(rc)
		if err != nil {
			return startup{}, err
		}
		info, err = os.Stat(target)
		if err != nil {
			return startup{}, err
		}
		if !info.Mode().IsRegular() {
			return startup{}, fmt.Errorf("Expected a regular Bash startup file: %s", output.ShortPath(rc))
		}
		permissions = info.Mode().Perm()
		data, err := os.ReadFile(target)
		if err != nil {
			return startup{}, err
		}
		previous = string(data)
	}

	lines := strings.Split(previous, "\n")
	start, end := slices.Index(lines, hookBegin), slices.Index(lines, hookEnd)
	if start != end && (start < 0 || end < start || slices.Contains(lines[start+1:], hookBegin) || slices.Contains(lines[end+1:], hookEnd)) {
		return startup{}, fmt.Errorf("Incomplete or duplicate %s markers in %s", output.ErrorCode("stowaway shell-hook"), output.ErrorCode(output.ShortPath(rc)))
	}
	return startup{rc, target, previous, permissions, lines, start, end}, nil
}

func blockFor(script string) string {
	return hookBegin + "\nif [[ $- == *i* ]]; then\n" + strings.TrimRight(script, " \r\n\t") + "\nfi\n" + hookEnd
}

func Status(script string) (string, output.GroupMarker, error) {
	file, err := readStartup()
	if err != nil {
		return "", output.IssueMarker, err
	}
	if file.start < 0 {
		return "Available", output.NeutralMarker, nil
	}
	if file.start != 0 || strings.Join(file.lines[file.start:file.end+1], "\n") != blockFor(script) {
		return "Update available", output.NeutralMarker, nil
	}
	return "Installed", output.SuccessMarker, nil
}

func Change(script string, install bool) error {
	file, err := readStartup()
	if err != nil {
		return err
	}
	next := file.previous
	action := "removed"
	if file.start >= 0 {
		next = strings.Join(slices.Delete(file.lines, file.start, file.end+1), "\n")
	} else if !install {
		output.Result("Bash reminders are not installed", output.NeutralMarker)
		return nil
	}
	if install {
		// Register before ble.sh captures PROMPT_COMMAND during startup.
		next = blockFor(script) + "\n" + next
		action = "installed"
		if file.start >= 0 {
			action = "updated"
		}
	}
	if file.previous == next {
		output.Result("Bash reminders are already installed", output.NeutralMarker)
		return nil
	}
	tmp, err := os.MkdirTemp(filepath.Dir(file.target), ".stowaway-hook-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	staged := filepath.Join(tmp, "bashrc")
	if err := os.WriteFile(staged, []byte(next), 0600); err != nil {
		return err
	}
	if err := os.Chmod(staged, file.permissions); err != nil {
		return err
	}
	if err := os.Rename(staged, file.target); err != nil {
		return err
	}
	output.Result("Bash hook "+action+" in "+output.Code(output.ShortPath(file.rc))+".", output.SuccessMarker)
	output.Say("Applies to new interactive Bash sessions.")
	return nil
}
