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

[Install](#install) · [Common tasks](#common-tasks) · [Stores](#stores) · [FAQ](#faq) · [Integrations](#integrations) · [Guides](#guides)

## Quick start

**In your existing worktree**, share common ignored files and folders
such as `.env`, `.vscode/` and Claude Code settings.
Stowaway comes with [default patterns](docs/configuration.md#choose-files-by-pattern) you can customize.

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

Stowaway keeps one copy of each file in a local [store](#stores)
and creates symbolic links to it in your worktrees.

## Install

On macOS or Linux (arm64 or amd64), run this command to install or update Stowaway.

```sh
curl -fsSL https://raw.githubusercontent.com/makary-s/stowaway/main/install.sh | bash
```

Make sure `~/.local/bin` is on your `PATH`, then run `stowaway --version` to check the installation.

[Install a specific version or uninstall Stowaway](docs/installation.md)

## Common tasks

### Share and restore files

By default, Stowaway looks for files in the current directory and its
subdirectories. For example, if you work in a monorepo and only want to
share files for one service, run `stowaway link` from that service's directory.
Add `--dry-run` to preview changes.

- `stowaway` restores missing links and leaves local files alone.
- `stowaway link` also shares new files and folders matching your [patterns](docs/configuration.md#choose-files-by-pattern).
- `stowaway link --restore-only .env` restores just the named file if missing.

To share specific ignored paths, combine files, folders and [quoted globs](docs/files.md#paths-and-globs).
A trailing `/` shares the whole folder as one link.

```sh
stowaway link .env.local .claude/commands/ 'services/*/.env'
```

### Check status and resolve conflicts

Run `stowaway status` to see what's linked, local or missing. Use `--issues`
for paths that need attention or `--type missing,broken` to filter by state.

Suppose you already share `.env`, but a new worktree has its own `.env`.
When you run `stowaway`, it leaves the local file untouched. You now have
two versions — one local and one shared.

Run `stowaway diff .env` to compare them. **The output can reveal secrets.**
You can keep both versions separate or choose which one to use.

- `stowaway link .env --use-shared` discards local edits and reconnects this worktree.
- `stowaway link .env --use-local` replaces the shared file with your copy in **every linked worktree**.

For [folders](docs/files.md#choosing-a-version), either choice replaces the entire
destination folder without merging.

### Stop sharing a file

**Keep a private copy.** Suppose you need a different port in just
this worktree. Run `stowaway unlink --keep .env` before editing it.
Your changes will stay local. Run `stowaway link .env` to reconnect.

**Remove the file from this worktree.** Run `stowaway unlink .env`.
Other worktrees keep using the shared file. Run `stowaway` to restore it.

**Stop sharing this copy across worktrees.** Run `stowaway unlink .env --keep --forget`
to keep a local copy and **delete the shared version**. Links to the deleted
file in other worktrees will break. Run `stowaway link .env --prune` in each
affected worktree to [remove the broken link](docs/recovery.md).

## Stores

A store is where Stowaway keeps your shared files. By default, all
worktrees of the same project use the same store.

Suppose two worktrees need a different `.env` for testing. You can
give them a [separate store](docs/storage.md) so they share changes
with each other without affecting your other worktrees.

## FAQ

### Which files does Stowaway share by default?

Running `stowaway` only restores missing links. With the
[default patterns](internal/project/defaults.yaml), `stowaway link` shares
ignored files and folders such as `.env`, `.env.local`, Docker Compose overrides,
Claude Code settings, Codex skills, Cursor and Windsurf rules, and `.vscode/`.

Run `stowaway config` to find your settings or `stowaway config --print-defaults`
to see the original [patterns](docs/configuration.md#choose-files-by-pattern).

### Can I choose which files to share once per repository?

Yes. Run `stowaway link .env config/dev.toml` once, then `stowaway` in each
new worktree. Both files must be ignored, even when selected explicitly.

### What happens if I try to share a file Git already tracks?

Stowaway leaves it unchanged, even if you later add it to `.gitignore`.
If Git tracks `.env`, `stowaway link .env` reports an error. Running
`stowaway link` without paths skips it and shares other matches.

### What happens if I delete a file inside a shared folder?

**The file disappears from every worktree linked to that folder.** Additions
and renames are shared too. For example, to edit Claude Code commands in just
one worktree, run `stowaway unlink --keep .claude/commands` there first.

### Can I share files between separate Git clones?

Yes. Stowaway recognizes clones with the same Git `origin` on your machine.
Run `stowaway` in the other clone to restore the missing links.

## Integrations

- [VS Code](editors/vscode/README.md) lets you review missing files, restore them and compare versions.
  Run `stowaway integrations install vscode` with `code` on your `PATH`, then reload VS Code.
- [Bash](shell/README.md) reminds you when you enter a worktree with missing files.
  Run `stowaway integrations install bash`, then open a new shell.

## Guides

- [Files, folders and glob patterns](docs/files.md)
- [Customizing default patterns](docs/configuration.md)
- [Managing multiple stores](docs/storage.md)
- [Removing shared files and recovering broken links](docs/recovery.md)
- [Working with other version control systems](docs/plugins.md)
- [Using Stowaway in scripts](docs/json.md)
