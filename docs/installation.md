# Install, update or remove Stowaway

The installer places one executable in `~/.local/bin`. It leaves your shell
startup files, config and stores alone. If the shell finds another copy first,
run `type -a stowaway` and put `~/.local/bin` first on your `PATH`.

## Get the installer

From a checkout, use [install.sh](../install.sh) directly. Otherwise, download
it into an empty directory with curl.

```sh
curl -fsSL https://raw.githubusercontent.com/makary-s/stowaway/main/install.sh -o install.sh
```

## Choose a release

Review the downloaded script. Run one of the following commands.

| Goal | Command |
| --- | --- |
| Install or update to the latest published release | `bash install.sh` |
| Install a specific release (example tag) | `bash install.sh --version v1.2.3` |
| Replace a development link with a release | `bash install.sh --force` |
| See installer options | `bash install.sh --help` |

For a pinned installation from stdin, pass the tag to Bash like this.

```sh
curl -fsSL https://raw.githubusercontent.com/makary-s/stowaway/main/install.sh | bash -s -- --version v1.2.3
```

The tag selects the binary. The installer itself comes from the default
branch. Run `stowaway --version` to check which build your shell uses.

The installer uses an authenticated GitHub CLI when available and curl
otherwise. It downloads the binary and `checksums.txt` from the same release,
checks SHA-256 with `sha256sum` or `shasum`, then runs the staged binary to
check its version before replacing the installed command.

For a [development installation](../CONTRIBUTING.md#development-installation),
run `./scripts/install-dev` in the checkout. Switching between a release binary
and a development link requires `--force`. Replacing a link leaves its target
in the checkout intact.

## Optional VS Code extension

With `code` on your PATH, run `stowaway integrations install vscode`
to download the most recently published stable extension, verify its SHA-256
checksum and install it. Repeat to update independently of the Stowaway CLI.
Without `code`, the same command prints a download link and
[manual installation steps](../integrations/editors/vscode/README.md#manual-installation)
for VS Code and compatible editors.

For local builds, see the [extension guide](../integrations/editors/vscode/README.md#local-development).

## Uninstall

Run `stowaway integrations remove git.worktree` in each repository where you
enabled automatic restore. Remove each user-wide plugin hook once with
`stowaway integrations remove <plugin>.worktree`, replacing `<plugin>` with
the plugin name.

Remove the extension with `stowaway integrations remove vscode` or from your
editor's Extensions view before uninstalling the CLI.

If you enabled [Bash reminders](../integrations/shell/README.md), run
`stowaway integrations remove bash` first to remove the managed block.
Then run `bash install.sh --uninstall` to remove the binary or symlink.
The shared files and links in your working copies stay in place.

[Back to Stowaway](../README.md)
