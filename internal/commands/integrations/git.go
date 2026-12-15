package integrations

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var errOutsideGit = errors.New("open a Git repository to manage git.worktree")
var errTraditionalHook = errors.New("use the hooks directory")

// A clone also receives a null previous HEAD. Only linked worktrees have a
// per-worktree Git directory distinct from the common directory.
func linkedGitRoot() (string, error) {
	out, err := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("cannot identify Git worktree: %w", err)
	}
	paths := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(paths) != 3 {
		return "", errors.New("could not read Git worktree paths")
	}
	if paths[0] == paths[1] {
		return "", nil
	}
	return paths[2], nil
}

const gitHookName = "stowaway-worktree"
const manualHook = "Add this call to your existing post-checkout handler, preserving its exit status:\nstowaway worktree-hook git \"$@\" || :"

func gitCommonDir() (string, error) {
	probe := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	probe.Env = append(os.Environ(), "LC_ALL=C")
	out, err := probe.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && strings.Contains(string(exit.Stderr), "not a git repository") {
			return "", errOutsideGit
		}
		return "", fmt.Errorf("cannot locate Git directory: %w", err)
	}
	return filepath.EvalSymlinks(strings.TrimSuffix(string(out), "\n"))
}

func gitHook(action string) (bool, error) {
	common, err := gitCommonDir()
	if err != nil {
		return false, err
	}
	path := filepath.Join(common, "hooks", "post-checkout")
	// Keep an existing file-based installation working across Git upgrades.
	ours, fileErr := manageLauncher(path, "git", "status")
	if !ours {
		installed, err := namedGitHook(action)
		if !errors.Is(err, errTraditionalHook) {
			return installed, err
		}
	}
	if action == "remove" && ours {
		return manageLauncher(path, "git", action)
	}
	hooksPath, err := exec.Command("git", "config", "--get", "core.hooksPath").Output()
	if err == nil {
		return false, fmt.Errorf("Git uses core.hooksPath %q. %s", strings.TrimSpace(string(hooksPath)), manualHook)
	}
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
		return false, fmt.Errorf("cannot check core.hooksPath: %w", err)
	}
	if fileErr != nil && !(ours && action == "install") {
		return false, fmt.Errorf("%w. %s", fileErr, manualHook)
	}
	return manageLauncher(path, "git", action)
}

// Prefer a repository-local named hook when Git supports it. A traditional
// hook owned by someone else can then continue running alongside ours.
func namedGitHook(action string) (bool, error) {
	const prefix = "hook." + gitHookName + "."
	const pattern = `^hook\.stowaway-worktree\.`
	command := "/bin/sh -c '" + strings.ReplaceAll(launcher("git"), "'", "'\\''") + "' stowaway"
	data, err := exec.Command("git", "config", "-z", "--get-regexp", pattern).Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
			return false, fmt.Errorf("cannot check Git hook settings: %w", err)
		}
	}
	var hasCommand, hasEvent bool
	// Refuse to overwrite a global, included, duplicated or edited entry.
	if len(data) > 0 {
		local, err := exec.Command("git", "config", "--local", "--no-includes", "-z", "--get-regexp", pattern).Output()
		if err != nil || string(local) != string(data) {
			return false, fmt.Errorf("hook.%s is configured outside the repository config. Left it unchanged", gitHookName)
		}
	}
	for _, entry := range strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00") {
		switch {
		case entry == "":
			continue
		case !hasCommand && entry == prefix+"command\n"+command:
			hasCommand = true
		case !hasEvent && entry == prefix+"event\npost-checkout":
			hasEvent = true
		default:
			return false, fmt.Errorf("existing or modified hook.%s in local Git config. Left it unchanged", gitHookName)
		}
	}
	if !hasCommand && hasEvent {
		return false, fmt.Errorf("hook.%s has an event without a Stowaway command. Check local Git config", gitHookName)
	}
	if action == "remove" && hasCommand {
		// Remove the event first so an interruption leaves an inert command.
		if hasEvent {
			if err := gitConfig("--fixed-value", "--unset", prefix+"event", "post-checkout"); err != nil {
				return false, err
			}
		}
		return false, gitConfig("--fixed-value", "--unset", prefix+"command", command)
	}
	if err := exec.Command("git", "hook", "list", "post-checkout").Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			// Git before named hooks reports an unknown subcommand (usage).
			if exit != nil && exit.ExitCode() == 129 && !hasCommand {
				return false, errTraditionalHook
			}
			return false, fmt.Errorf("cannot list Git hooks. Check your Git version and configuration: %w", err)
		}
	}
	if action == "install" {
		if !hasCommand {
			if err := gitConfig(prefix+"command", command); err != nil {
				return false, err
			}
		}
		if !hasEvent {
			return true, gitConfig(prefix+"event", "post-checkout")
		}
	}
	// A partial install with our exact command is inert until the event
	// exists. Let the next install finish registering it.
	return hasEvent, nil
}

func gitConfig(args ...string) error {
	cmd := exec.Command("git", append([]string{"config", "--local"}, args...)...)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("could not update hook.%s in local Git config: %w", gitHookName, err)
	}
	return nil
}
