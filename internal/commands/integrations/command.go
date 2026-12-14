package integrations

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/hook"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
)

type integration struct {
	name, description string
	status            func() (string, output.GroupMarker, error)
	change            func(bool) error
}

func New(code *int, script string) *cobra.Command {
	items := []integration{
		{
			"bash", "Missing file reminders",
			func() (string, output.GroupMarker, error) { return hook.Status(script) },
			func(install bool) error { return hook.Change(script, install) },
		},
		{"vscode", "VS Code extension", vscodeStatus, changeVSCode},
	}
	list := func(_ []string, _ execution.Options) (int, error) {
		var rows []output.Row
		var problems []string
		for _, item := range items {
			state, marker, err := item.status()
			if err != nil {
				state = "Could not check"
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
			for _, item := range items {
				if item.name == args[0] {
					if err := item.change(install); err != nil {
						return 2, err
					}
					return 0, nil
				}
			}
			return 2, fmt.Errorf("Unknown integration %q. Choose bash or vscode. Run stowaway integrations to check availability.", args[0])
		}
	}
	c := execution.Command(code, "integrations", "Manage Bash reminders and the VS Code extension", cobra.NoArgs, list)
	c.Long = "Check which integrations are installed. Choose bash for missing file reminders or vscode for the editor extension."
	c.Example = "stowaway integrations\nstowaway integrations install bash\nstowaway integrations install vscode"
	install := execution.Command(code, "install <name>", "Install or update an integration", cobra.ExactArgs(1), change(true))
	install.Long = "Install Bash reminders in ~/.bashrc or install the latest stable VS Code extension from GitHub Releases. VS Code installation requires code and an authenticated gh CLI."
	install.Example = "stowaway integrations install bash\nstowaway integrations install vscode"
	remove := execution.Command(code, "remove <name>", "Remove an integration and keep shared files", cobra.ExactArgs(1), change(false))
	remove.Example = "stowaway integrations remove bash\nstowaway integrations remove vscode"
	c.AddCommand(install, remove)
	return c
}
