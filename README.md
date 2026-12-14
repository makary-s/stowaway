# <img src="editors/vscode/media/stowaway.svg" width="36" height="36" align="absmiddle" alt=""> Stowaway

**Share ignored files and folders across worktrees.**

Edit a shared file in one worktree and the change is immediately visible
in every other worktree linked to the same copy.

**Ready out of the box.** Stowaway can share `.env` files, AI agent settings
and skills, editor configurations and Docker Compose overrides. You can also
choose other ignored files and folders.

**Automatic project detection.** Stowaway recognizes worktrees and separate
clones of the same repository. Choose what to share once, then run `stowaway`
in each new working copy. Git support is built in. You can use
[plugins](docs/plugins.md) for other version control systems.

**Careful with your files.** Everything stays on your machine, outside version
control. If a local file differs from the shared version, Stowaway keeps both
until you decide which one to use.

[Install](#install) · [Common tasks](#common-tasks) · [Integrations](#integrations) · [Guides](#guides)

## Quick start

**In your existing worktree**, share ignored files and folders matching
your [configured patterns](docs/configuration.md#choose-files-by-pattern).

> [!TIP]
> Matches can include **secrets and entire folders**. Run
> `stowaway link --dry-run` to review the list first.

```sh
stowaway link
```

To share only `.env`, run `stowaway link .env` instead.

**In each new worktree**, restore your shared files.

```sh
stowaway
```

This restores missing links and leaves existing local files alone.
Run `stowaway link` again when you want to share new matches.

Stowaway keeps one copy of each file in a local [store](#try-different-settings-in-one-worktree)
and creates symbolic links to it in your worktrees.

## Install

On macOS or Linux (arm64 or amd64), run this command to install or update Stowaway.

```sh
curl -fsSL https://raw.githubusercontent.com/makary-s/stowaway/main/install.sh | bash
```

Make sure `~/.local/bin` is on your `PATH`, then run `stowaway --version` to check the installation.

[Install a specific version or uninstall Stowaway](docs/installation.md)

## Common tasks

Add `--dry-run` to `stowaway`, `stowaway link` or `stowaway unlink` to preview changes.

| What you want to do | Command |
| --- | --- |
| Restore missing shared files | `stowaway` |
| Share new matches and restore missing links | `stowaway link` |
| Share a single file | `stowaway link .env` |
| Combine files, folders and [glob patterns](docs/files.md#paths-and-globs) | `stowaway link .env.local .claude/commands/ 'services/*/.env'` |
| See which files are linked, local or missing | `stowaway status` |
| Compare local and shared versions | `stowaway diff .env` |
| Keep an independent local copy | `stowaway unlink --keep .env` |
| Find your configuration file | `stowaway config` |

Stowaway works in the current directory and its subdirectories. In a monorepo,
run it inside a service to limit changes to that service. Separate clones
with the same Git `origin` can also share files.

In a shared folder, **adding, renaming or deleting files affects every linked worktree**.

### Keep a local copy

To use a different port or database connection in one worktree, make an
independent copy there **before editing**.

```sh
stowaway unlink --keep .env
```

Other worktrees continue using the shared file. Your copy stays independent
even when you run `stowaway` or `stowaway link` again.

### Resolve conflicting versions

If you already have a different `.env` in a worktree, Stowaway keeps both
versions. Compare them with `stowaway diff .env`. **The output can reveal secrets.**

You can leave them separate or choose which version to keep.

| What you want to do | Command |
| --- | --- |
| Discard local edits and reconnect to the shared file | `stowaway link .env --use-shared` |
| Update the shared file in every linked worktree with your local version | `stowaway link .env --use-local` |

For folders, either choice [replaces the entire destination folder](docs/files.md#choosing-a-version).

### Try different settings in one worktree

Want to try a different database and Docker Compose setup together?
Clone your shared files into a separate [store](docs/storage.md) and switch
just this worktree to it. If your links use `default`, run these commands
from the worktree root.

```sh
stowaway storage clone default experiment
stowaway storage switch experiment
```

Edits you make in `experiment` leave worktrees using `default` untouched.
Switch back with `stowaway storage switch default`.

## Integrations

| Integration | What it does | Install |
| --- | --- | --- |
| [VS Code](editors/vscode/README.md) | Review and restore missing files when you open a worktree. Compare versions in the editor. | `stowaway integrations install vscode` (requires `code` on your `PATH`) |
| [Bash](shell/README.md) | Get a reminder when you enter a worktree with missing files. | `stowaway integrations install bash`, then open a new shell |

## Guides

- [Files, folders and glob patterns](docs/files.md)
- [Customizing default patterns](docs/configuration.md)
- [Managing multiple stores](docs/storage.md)
- [Removing shared files and recovering broken links](docs/recovery.md)
- [Working with other version control systems](docs/plugins.md)
- [Using Stowaway in scripts](docs/json.md)
