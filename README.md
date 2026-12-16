# <img src="assets/stowaway.svg" width="48" height="48" align="absmiddle" alt=""> Stowaway

**Share `.env` and other ignored files across worktrees and clones on your machine.**

Set up Stowaway once and switch between working copies without copying files
or reconfiguring your tools. Edit a shared file in one worktree and the change
is immediately visible in every other worktree that shares it.

- **Ready out of the box.** Built-in patterns work without manual configuration.
  Stowaway offers [integrations](#integrations) for the tools you use, including
  [automatic restore](docs/integrations.md#automatic-restore-in-git) for new worktrees.
  You can [pick individual files and folders](#share-files-and-folders-by-name-or-glob)
  or [customize the patterns](docs/configuration.md#choose-files-by-pattern).
- **Automatic project detection.** Choose what to share once per project.
  Stowaway [recognizes which worktrees and clones belong together](docs/plugins.md#project-detection).
- **Careful with your files.** Stowaway won't overwrite your edits or delete
  a shared copy unless you explicitly ask. It never uploads your files or
  adds them to Git.

[Install](#install) · [Quick start](#quick-start) · [Everyday use](#everyday-use) · [Integrations](#integrations) · [Explore more](#explore-more) · [FAQ](#faq)

## Install

**Upgrading an existing store?** This CLI only supports the new `v2` layout.
It cannot migrate old stores or reconnect old links automatically. Follow
the [upgrade steps](docs/storage.md#upgrade-an-existing-store) with your
previous CLI before installing this version.

On macOS or Linux (arm64 or amd64), install or update the CLI with

```sh
curl -fsSL https://raw.githubusercontent.com/makary-s/stowaway/main/install.sh | bash
```

Put `~/.local/bin` on your `PATH` and run `stowaway --version`.
[Installation options](docs/installation.md) · [Build from source](CONTRIBUTING.md#development-installation)

## Quick start

In an existing worktree, preview which ignored files and folders match your
patterns. The [defaults](internal/project/defaults.yaml) cover `.env` files,
editor settings, AI agent skills, Docker Compose overrides, etc.

```sh
stowaway init --dry-run
```

Review the list for **secrets and entire folders**. The next command asks about
integrations, then shares matching files **without another confirmation**.

```sh
stowaway init
```

Accept `git.worktree` during setup to restore links automatically. Only enable
it in trusted repositories. Each new worktree gets access to shared files
across the entire repository.

```sh
git worktree add ../feature-x
cd ../feature-x
stowaway status
```

Change a port in the shared `.env` file in `feature-x` and you'll see the new
value in your original worktree too.

## Everyday use

### Share files and folders by name or glob

```sh
stowaway .env.local
stowaway .vscode/
stowaway 'services/*/.env'
```

You can combine all three in one command. Quote [globs](docs/files.md#paths-and-globs)
so Stowaway expands them. A trailing `/` shares a [whole folder](docs/files.md#directories)
as one link. In Git, use `.vscode` in `.gitignore` to cover both the folder and the link.
Stowaway also reads [global Git ignore rules](docs/plugins.md#ignore-rules).
For a one-time exception, see [sharing with `--force`](docs/files.md#one-time-ignore-exceptions).

### Restore files in another worktree or clone

```sh
stowaway
```

This restores missing links, keeps local files intact and reports remaining issues.
To restore just one file, run `stowaway --restore-only .env`.
To share new matches too, rerun
`stowaway init`. Run `stowaway config` to find your pattern settings.

In a monorepo, run Stowaway from a [service directory](docs/storage.md#working-in-a-subtree)
to limit which files it links there. If you connect two existing projects
through Git's `origin`, [merging their shared files](docs/storage.md#merging-git-projects)
applies to the entire project.

### Check what's linked or missing

```sh
stowaway status
stowaway status --issues
stowaway status --type missing,broken
```

For scripts, use [`stowaway status --json`](docs/json.md#inspect).

### Keep a private copy

Need a different port in just this worktree? Run this before editing `.env`.

```sh
stowaway drop .env --keep
```

Edits now stay local, even after `stowaway init`. To share a different configuration
among several test worktrees, give them a [separate store](docs/storage.md#try-a-private-copy).

### Resolve a conflict

If this worktree has its own `.env`, compare it with `stowaway diff .env`.
To read the shared version alone, use `stowaway show --shared .env`.
**Both commands can reveal secrets.** Keep both copies separate or choose one.

- `stowaway .env --use-shared` discards local edits and reconnects this worktree.
- `stowaway .env --use-local` replaces the shared file in **every linked worktree**.

For [folders](docs/files.md#choosing-a-version), either choice replaces the entire destination without merging.

### Stop sharing a file

Run `stowaway drop .env` to remove the link here. Other worktrees keep using
the file. Run `stowaway` to bring it back.

To keep a local copy here and **delete the shared version**, run
`stowaway drop .env --keep --forget`. This breaks links in other worktrees.
Sharing the same path again reconnects those links, even if a folder replaces
the file. To prevent that, [remove the broken link](docs/recovery.md)
with `stowaway .env --prune` in each affected worktree before sharing it again.

## Integrations

`stowaway init` offers available integrations and remembers your answers.
Run it again after adding a plugin or installing a missing tool.

| Integration | What it does |
| --- | --- |
| [Git](docs/integrations.md#automatic-restore-in-git) | Restores links when you create a worktree in this repository. |
| [Bash](shell/README.md) | Reminds you about missing files when you enter a working copy. |
| [VS Code](editors/vscode/README.md) | Lets you review missing files, restore them and compare versions. |
| [VCS plugins](docs/plugins.md) | Add support for other version control systems and their worktree hooks. |

Run `stowaway integrations` to [check or change your choices](docs/integrations.md).
`stowaway init --yes` accepts new plugin hooks, including user-wide ones.
Bash and VS Code still ask in a terminal. For [unattended setup](docs/json.md#change-files),
use `stowaway init --yes --json`.

## Explore more

| Task | Where to start |
| --- | --- |
| Customize what `init` shares | [Default patterns](docs/configuration.md#choose-files-by-pattern) · [Ignore rules](docs/plugins.md#ignore-rules) |
| Select files and folders | [Paths and globs](docs/files.md#paths-and-globs) · [External symlinks](docs/files.md#external-symlinks) |
| Work across projects and copies | [Monorepos](docs/storage.md#working-in-a-subtree) · [Git worktrees and clones](docs/plugins.md#project-detection) · [Named stores](docs/storage.md) |
| Extend Stowaway | [Manage plugins](docs/plugins.md#manage-plugins) · [Write a plugin](docs/plugins.md#example-plugin) |
| Automate setup and inspection | [Non-interactive setup](docs/json.md#change-files) · [JSON API](docs/json.md) |
| Recover after a problem | [Broken links](docs/recovery.md) · [Interrupted commands](docs/recovery.md#interruptions-and-recovery) |

## FAQ

**Where do my secrets live?** Stowaway keeps one copy of each shared file in a
[local store](docs/storage.md#where-files-live) outside the working tree and creates
symlinks in your worktrees. Code in a linked worktree can read them. Enable
automatic restore only for worktrees you trust.

**Can I share a tracked file?** Stowaway leaves tracked files alone, even if you
add them to `.gitignore`. An explicit request reports an error. `init` skips the file.

**What if I delete a file inside a shared folder?** It disappears from every
linked worktree. Additions and renames are shared too. To make private changes,
detach the whole folder first with `stowaway drop .vscode --keep`.
