package integrations

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/link"
	"stowaway/internal/filesystem"
	"stowaway/internal/project"
	"stowaway/internal/worktree"
)

// Restore is the private entry point used by both kinds of launcher.
func Restore(args []string) error {
	if len(args) < 2 {
		return errors.New("missing worktree event arguments")
	}
	source, root := args[0], args[1]
	if source == "git" {
		if len(args) != 4 || args[3] != "1" || args[1] == "" || strings.Trim(args[1], "0") != "" {
			return nil
		}
		var err error
		root, err = linkedGitRoot()
		if err != nil || root == "" {
			return err
		}
	} else if len(args) != 2 {
		return errors.New("expected one worktree root")
	}
	cfg, err := project.ResolveWorktree(source, root)
	if err != nil || cfg == nil {
		return err
	}
	if err := restore(cfg); err != nil {
		if strings.Contains(err.Error(), "stowaway status") {
			return err
		}
		return fmt.Errorf("%w\nCheck the new working copy with\nstowaway status", err)
	}
	return nil
}

func restore(cfg *project.Config) error {
	tree, err := worktree.Open(cfg, worktree.Change)
	if err != nil {
		return err
	}
	// Collect the same per-path results as the machine interface without
	// printing a report or running the interactive follow-up status check.
	var report execution.Report
	code, err := link.Run(tree, nil, execution.Options{JSON: true, Report: &report}, false)
	if err != nil {
		return err
	}
	for _, result := range report.Results {
		if result.Error != nil {
			return fmt.Errorf("restore incomplete at %q: %w", result.Path, result.Error)
		}
		if result.Action == "broken" || result.Action == "external-broken" {
			return fmt.Errorf("left a broken link at %q", result.Path)
		}
	}
	if code != 0 {
		return fmt.Errorf("restore interrupted (exit %d)", code)
	}
	return nil
}

func worktreeIntegration(p project.Plugin, run func(string) (bool, error)) integration {
	name := p.Name + ".worktree"
	description := "Restore in new worktrees · User"
	if p.Builtin {
		description = "Restore in new worktrees · Repository"
	}
	return integration{name, description, func() (availability, string, error) {
		if !p.Enabled {
			return unavailable, "Plugin disabled", nil
		}
		installed, err := run("status")
		switch {
		case errors.Is(err, errOutsideGit):
			return unavailable, "Open a Git repository", nil
		case errors.Is(err, errUnavailable), errors.Is(err, exec.ErrNotFound):
			return unavailable, err.Error(), nil
		case err != nil:
			return unavailable, "", err
		case installed:
			return present, "Installed", nil
		default:
			return available, "Not installed", nil
		}
	}, func(install bool) error {
		action := "remove"
		if install {
			if !p.Enabled {
				return fmt.Errorf("Enable the %s plugin before installing %s.", p.Name, name)
			}
			action = "install"
		}
		_, err := run(action)
		return err
	}}
}

func launcher(provider string) string {
	// Plugin names are restricted to ASCII letters, digits, dots, dashes and underscores.
	filter := ""
	if provider == "git" {
		filter = `case "$1" in ''|*[!0]*) exit 0 ;; esac
[ "$3" = 1 ] || exit 0
`
	}
	return `#!/bin/sh
# Managed by Stowaway. Remove with stowaway integrations remove ` + provider + `.worktree
` + filter + `case ":$PATH:" in
    *::*|*:[!/:]*|*:"$PWD":*|*:"$PWD"/*)
        echo "stowaway: skipped restore. Use absolute PATH entries outside the worktree." >&2
        exit 0 ;;
esac
if command -v stowaway >/dev/null 2>&1; then
    stowaway worktree-hook ` + provider + ` "$@" || echo "stowaway: restore failed. Check your installation." >&2
else
    echo "stowaway: command not found. Check PATH and run stowaway in the new worktree." >&2
fi
exit 0
`
}

// Only the complete, unchanged launcher is ours. Publish it in one step
// without replacing a hook created while installation was in progress.
func manageLauncher(path, provider, action string) (bool, error) {
	content := launcher(provider)
	dir := filepath.Dir(path)
	if err := filesystem.CheckDirectories(filepath.Dir(dir), dir); err != nil {
		return false, err
	}
	info, err := filesystem.Entry(path)
	if err != nil {
		return false, err
	}
	if info != nil {
		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("expected a regular hook at %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		if string(data) != content {
			return false, fmt.Errorf("existing or modified hook at %s. Left it unchanged", path)
		}
		if action == "remove" {
			return false, os.Remove(path)
		}
		if info.Mode()&0100 == 0 {
			if action == "install" {
				return true, os.Chmod(path, 0700)
			}
			return true, fmt.Errorf("hook %s is not executable. Reinstall %s.worktree", path, provider)
		}
		return true, nil
	}
	if action != "install" {
		return false, nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(dir, ".stowaway-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(content)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0700)
	}
	if err == nil {
		err = os.Link(f.Name(), path)
	}
	return err == nil, err
}

func pluginHook(ctx context.Context, p project.Plugin, command, action string) (bool, error) {
	path := p.WorktreeLauncher()
	if action == "install" {
		// Check for a conflicting registration before creating the launcher.
		if _, err := runPluginHook(ctx, p, command, "status"); err != nil {
			return false, err
		}
		if _, err := manageLauncher(path, p.Name, "install"); err != nil {
			return false, err
		}
		// The driver may register the hook even if interrupted before returning.
		if err := p.GuardWorktree(); err != nil {
			return false, err
		}
		return runPluginHook(ctx, p, command, action)
	}
	present, err := manageLauncher(path, p.Name, "status")
	if err != nil && !(present && action == "remove") {
		return false, err
	}
	registered, err := runPluginHook(ctx, p, command, action)
	if err != nil {
		return false, err
	}
	if action == "remove" {
		if _, err := manageLauncher(path, p.Name, action); err != nil {
			return false, err
		}
		return false, p.UnguardWorktree()
	}
	// An interrupted install can leave our unchanged launcher on disk.
	// An absent registration is safe to retry with the same launcher.
	if registered && !present {
		return false, fmt.Errorf("incomplete registration at %s. Reinstall or remove %s.worktree", path, p.Name)
	}
	return registered, nil
}

var errUnavailable = errors.New("Installation unavailable")

func runPluginHook(ctx context.Context, p project.Plugin, command, action string) (bool, error) {
	cmd := exec.CommandContext(ctx, command, action, p.WorktreeLauncher())
	cmd.Dir = p.Path
	_, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		if action == "status" {
			switch exit.ExitCode() {
			case 1:
				return false, nil
			case 3:
				return false, errUnavailable
			}
		}
		if detail := strings.TrimSpace(string(exit.Stderr)); detail != "" {
			return false, errors.New(detail)
		}
	}
	if err != nil {
		return false, fmt.Errorf("%s %s: %w", command, action, err)
	}
	return action != "remove", nil
}
