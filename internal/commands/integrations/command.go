package integrations

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/hook"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/project"
)

type availability int

const (
	unavailable availability = iota
	available
	present
	updateAvailable
)

type integration struct {
	name, description string
	status            func() (availability, string, error)
	change            func(bool) error
}

func catalog(ctx context.Context, script string) ([]integration, error) {
	items := []integration{
		{
			"bash", "Missing file reminders",
			func() (availability, string, error) {
				installed, update, err := hook.Status(script)
				switch {
				case err != nil:
					return unavailable, "", err
				case update:
					return updateAvailable, "Update available", nil
				case installed:
					return present, "Installed", nil
				}
				if _, err := exec.LookPath("bash"); err != nil {
					return unavailable, "Command 'bash' not found", nil
				}
				return available, "Available", nil
			},
			func(install bool) error { return hook.Change(script, install) },
		},
		{
			"vscode", "VS Code extension",
			func() (availability, string, error) { return vscodeStatus(ctx) },
			func(install bool) error { return changeVSCode(ctx, install) },
		},
	}
	plugins, err := project.Plugins()
	for _, plugin := range plugins {
		if plugin.Builtin {
			items = append(items, worktreeIntegration(plugin, gitHook))
			continue
		}
		if plugin.Missing {
			err = errors.Join(err, fmt.Errorf("missing plugin at %s", plugin.Path))
			continue
		}
		path, problem := plugin.WorktreeCommand()
		if path != "" || problem != nil {
			items = append(items, worktreeIntegration(plugin, func(action string) (bool, error) {
				if problem != nil {
					return false, problem
				}
				return pluginHook(ctx, plugin, path, action)
			}))
		}
	}
	return items, err
}

func names(items []integration) string {
	var list []string
	for _, item := range items {
		list = append(list, item.name)
	}
	return strings.Join(list, ", ")
}

func (item integration) worktree() bool {
	return strings.HasSuffix(item.name, ".worktree")
}

func lookup(ctx context.Context, script, name string) (integration, error) {
	items, err := catalog(ctx, script)
	for _, item := range items {
		if item.name == name {
			return item, nil
		}
	}
	if err != nil {
		return integration{}, err
	}
	return integration{}, fmt.Errorf("Unknown integration %q. Available integrations: %s", name, names(items))
}

// Reopen the catalog after any prompt. Never hold the plugin lock while
// waiting for input, or call a driver that was disabled in the meantime.
func changeIntegration(ctx context.Context, script, name string, install, quiet bool) error {
	if strings.HasSuffix(name, ".worktree") && name != "git.worktree" {
		lock, err := project.LockPlugins()
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	item, err := lookup(ctx, script, name)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := item.change(install); err != nil {
		return err
	}
	if item.worktree() && !quiet {
		title := "Removed " + name + ". Existing links are unchanged."
		if install {
			title = "Installed " + name + ". New worktrees will restore shared files."
		}
		output.Result(title, output.SuccessMarker)
	}
	return remember(name)
}

func New(code *int, script string) *cobra.Command {
	list := func(_ []string, _ execution.Options) (int, error) {
		var rows []output.Row
		var problems []string
		items, err := catalog(context.Background(), script)
		if err != nil {
			problems = append(problems, err.Error())
		}
		for _, item := range items {
			kind, state, err := item.status()
			marker := output.NeutralMarker
			if kind == present {
				marker = output.SuccessMarker
			}
			if err != nil {
				state = "Could not check"
				marker = output.IssueMarker
				problems = append(problems, item.name+": "+err.Error())
			}
			rows = append(rows, output.Row{Name: marker.Symbol() + " " + item.name, Description: item.description + " · " + state})
		}
		output.Rows("Integrations", rows)
		output.Hint("Install or update with\nstowaway integrations install <name>\nRemove with\nstowaway integrations remove <name>")
		if len(problems) > 0 {
			return 1, fmt.Errorf("%s", strings.Join(problems, "\n"))
		}
		return 0, nil
	}
	change := func(install bool) execution.Handler {
		return func(args []string, _ execution.Options) (int, error) {
			if err := changeIntegration(context.Background(), script, args[0], install, false); err != nil {
				return 2, err
			}
			return 0, nil
		}
	}
	c := execution.Command(code, "integrations", "Manage worktree hooks, Bash reminders and VS Code", cobra.NoArgs, list)
	c.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		c.Parent().HelpFunc()(cmd, args)
		items, err := catalog(context.Background(), script)
		output.Field("Integrations", names(items))
		if err != nil {
			output.Warn(err.Error())
		}
	})
	install := execution.Command(code, "install <name>", "Install or update an integration", cobra.ExactArgs(1), change(true))
	install.Long = "Use git.worktree in a repository or <plugin>.worktree for a user-wide hook. Bash installs reminders in ~/.bashrc. If 'code' is missing from PATH, the vscode integration shows how to install the extension manually in VS Code or a compatible editor.\n\nEnable worktree hooks only for trusted copies. They automatically restore shared files, including secrets, across the entire new working copy."
	install.Example = "stowaway integrations install git.worktree\nstowaway integrations install bash\nstowaway integrations install vscode"
	remove := execution.Command(code, "remove <name>", "Remove an integration and keep shared files", cobra.ExactArgs(1), change(false))
	remove.Example = "stowaway integrations remove git.worktree\nstowaway integrations remove bash\nstowaway integrations remove vscode"
	c.AddCommand(install, remove)
	return c
}
