# <img src="editors/vscode/media/stowaway.svg" width="36" height="36" align="absmiddle" alt=""> Stowaway

**Share ignored files and directories across Git worktrees on the same machine.**

Your new worktree has the code, but it's missing your `.env` and local settings.
Once you've shared them from your first worktree, run `stowaway` in the new one.

```console
$ stowaway
✓ Linked to default (3)
    .env
    services/api/.env
    services/web/.env.local
```

**Start with `stowaway --dry-run` to see what will change.** A new config also
enables automatic sharing of matching ignored files, which may contain secrets.
Use `stowaway --no-auto-share` to restore links without adding new files.

## How it works

Stowaway keeps one copy of each shared file or directory in a local store.
Each working copy reaches it through a symbolic link. Edits are visible through
every link. Stowaway doesn't upload the files or commit them to Git.

```text
shop/.env      ──┐
                 ├──▶  local store / shop / .env
shop-fix/.env  ──┘
```

If a local file already occupies a shared path, the default command leaves
it in place. To experiment with your own copy, run `stowaway unlink --keep .env`.

## Installation

On macOS or Linux (arm64 or amd64), install the latest published release
with an authenticated [GitHub CLI](https://cli.github.com/) that can access
this repository. Release installs need no Go toolchain.

```sh
gh api repos/makary-s/stowaway/contents/install.sh -H 'Accept: application/vnd.github.raw+json' | bash
stowaway --version
```

The installer verifies SHA-256 and installs to `~/.local/bin/stowaway`.
Run it again to update. Before the first release, use
[`./install-dev.sh` from a checkout](CONTRIBUTING.md#development-installation).

[Pin a version or uninstall](docs/installation.md)

## Quick start

Suppose `shop` and `shop-fix` are worktrees of the same repository.
In `shop`, you already have three local files covered by `.gitignore`.
Start there and review the plan.

```console
$ stowaway --dry-run
Preview · no files will change
○ Would auto-share in default (3)
    .env
    services/api/.env
    services/web/.env.local
```

Run `stowaway` to share all three, or `stowaway link .env` to share just one.
Each shared file moves into the store and a link takes its place.

In `shop-fix`, run `stowaway --dry-run` and then `stowaway` to restore the
links shown at the top of this page. Check the tree with `stowaway status`.

```text
Files 3 · Need attention 0
  ✓ Linked 3

  ├── ✓ .env
  └── services
      ├── ✓ api/.env
      └── ✓ web/.env.local
```

File commands work in the current directory and below it. In a monorepo,
enter the service you want to work on before running them.

## Automatic sharing

The first `stowaway` or `stowaway link` in a project creates a personal config
if it's missing. The [default patterns](internal/project/defaults.yaml) include
environment files, Compose overrides and Terraform settings. Existing configs
stay untouched. Without `auto_share`, automatic sharing stays off.

The default patterns select ignored regular files. To share whole directories,
add [patterns ending in `/`](docs/configuration.md#automatic-sharing).
Automatic sharing skips symlinks and paths already in the store. Giving
`link` explicit paths or globs limits the operation to your selection.

Run `stowaway config` to find your file or `stowaway config --print-defaults`
to see the template. Set `auto_share.enabled` to `false` to disable discovery
while keeping your patterns.

## Everyday commands

| To do this | Run |
| --- | --- |
| Restore links, share matching files and see remaining issues | `stowaway` |
| Link files without the follow-up issue report | `stowaway link` |
| Share or restore one file | `stowaway link .env` |
| Share a whole directory through one link | `stowaway link .claude/commands/` |
| Inspect one file and see next steps | `stowaway status .env` |
| Show only paths that need attention | `stowaway status --issues` |
| Find the config file and see available settings | `stowaway config` |
| List stores and their locations | `stowaway storage` |

## Share a directory

Use `stowaway link .claude/commands/` to share a whole tree. Adding or deleting
a file in it immediately affects every linked worktree. The directory and its
replacement symlink must both be ignored. The tree must be free of tracked
files and nested symlinks. [See the directory rules and globs](docs/files.md#directories).

## Choose between two versions

If your local file differs from the shared one, use `stowaway diff .env`
to compare them. The output can reveal secrets. Choose one direction.

| Version to keep | Command | Effect |
| --- | --- | --- |
| Local | `stowaway link .env --use-local` | Replace the shared contents for every linked copy |
| Shared | `stowaway link .env --use-shared` | Discard local edits and reconnect this copy |

Add `--dry-run` to preview either choice. **For directories either choice
replaces an entire tree.** Stowaway protects [external symlinks](docs/files.md#external-symlinks)
unless you explicitly allow replacement with `--replace-symlinks`.

## Unlink a file or directory

| Command | In this worktree | In the store |
| --- | --- | --- |
| `stowaway unlink .env` | Remove the link | Keep the file |
| `stowaway unlink .env --keep` | Keep an independent copy | Keep the file |
| `stowaway unlink .env --keep --forget` | Keep an independent copy | Delete the file |
| `stowaway unlink .env --forget` | Remove the link | Delete the file |

**`--forget` can delete the last copy and break links in other worktrees.**
For a directory, `--keep` copies the whole tree and `--forget` deletes the shared tree.
A retained local copy can be shared again if it still matches your rules.

## Integrations

Run `stowaway integrations` to see what’s installed. Repeat an install command
to update that integration.

| Integration | Install or update | Remove |
| --- | --- | --- |
| [Bash reminders](shell/README.md) | `stowaway integrations install bash` | `stowaway integrations remove bash` |
| [VS Code extension](editors/vscode/README.md) | `stowaway integrations install vscode` | `stowaway integrations remove vscode` |

Open a new Bash session to get reminders at startup, on directory changes
and after detected branch switches. The hook never restores files.

```text
WARN [stowaway] 1 missing file · stowaway status --type missing
```

VS Code offers to restore missing files and folders when you open a working copy.
Review them with **Stowaway: Show Status** or use **Stowaway → Manage File or
Folder…** in Explorer to compare versions. A folder comparison lists changes
across the tree.
The installer uses `gh` and `code` to fetch the latest stable extension
from GitHub Releases. To install from a checkout, run `./editors/vscode/install-dev.sh`.

## Project plugins

Git support is built in. Run `stowaway plugin` to see which plugins are
enabled and in what order. To add support for another version control
system, install a [trusted local plugin](docs/plugins.md) with
`stowaway plugin add <directory>`.

## Guides

- [Configuration and automatic sharing](docs/configuration.md)
- [Status filters, scripts, globs and conflicts](docs/files.md)
- [JSON output and editor commands](docs/json.md)
- [Custom plugins and ignore rules](docs/plugins.md)
- [Named stores and working in subdirectories](docs/storage.md)
- [Broken links and interrupted commands](docs/recovery.md)
- [Contributing and running checks](CONTRIBUTING.md)
