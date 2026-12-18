# <img src="assets/stowaway.svg" width="48" height="48" align="absmiddle" alt=""> Stowaway

Bring your ignored `.env` into another worktree on the same machine. Change
the port there without affecting the first worktree. When you rotate a token,
publish the updated file to the other copies.

Stowaway keeps a local store per project. It recognizes linked Git worktrees
and [clones with the same origin](docs/plugins.md). Files stay on your machine
and out of the Git index. You can also [share a live directory](docs/files.md#share-a-skills-directory)
when everyone should see edits immediately.

## Install v2

From a checkout of this version on macOS or Linux with Go 1.26.1 or later, run

```sh
./scripts/install-dev
export PATH="$HOME/.local/bin:$PATH"
stowaway --version
```

This is a development build for **new installations**. If you already use v1,
keep its CLI, hooks and data separate. See [installation and isolation](docs/installation.md)
before trying v2. There is no automatic migration.

## Bring a file into a second worktree

Start in a Git worktree with an existing, ignored `.env`. Run these commands
from the directory containing it.

```sh
stowaway add .env
stowaway status
```

The local file stays in place. Stowaway saves a shared copy and remembers
the version you started from. In the corresponding directory of a second
worktree where `.env` is missing, run

```sh
stowaway pull .env
```

You now have two independent files. If the second worktree already had a
private `.env`, Stowaway leaves it alone, even if its contents match.

Change the port in the second file and run `stowaway status`. It shows
`modified`. A regular pull leaves that edit alone. To end the experiment,
review the change privately with `stowaway diff .env`. If you want to discard
**all** local edits to that file, run `stowaway restore .env`.

For command-specific examples, try `stowaway push --help` or
`stowaway link resume --help`. Set `NO_COLOR=1` for plain terminal output.

In [VS Code](integrations/editors/vscode/README.md), right-click an ignored
file and choose **Stowaway → Add**. Use **Compare with Shared Version** to
review changes before pushing. Look for 🎟↔ on an
independent copy, 🎟🔗 on a live link and 🎟Ⅱ on a paused link. Hover over
the file or managed folder to see its state and store.

## Publish a token change

Update the token in the first worktree. Check that you want to share the
whole file, including its port and permissions. A diff may expose secrets.

```sh
stowaway diff .env
stowaway push .env --dry-run
stowaway push .env
```

Look for `Published` next to the file. **Delivery** summarizes receiving
worktrees. Use `push -v` for individual results. A skipped receiver does not undo
the publication.

The default `safe` mode updates existing clean copies in known, reachable
worktrees during the push. In a worktree that missed it, run `stowaway pull .env`.
If both versions changed, [inspect the conflict](docs/recovery.md) before
choosing one. Reload externally updated files before saving an old editor buffer.

## Prepare a service

From the service directory, preview what Stowaway would restore and which
new files it would share. Run `init` only after reviewing both lists of actions.

```sh
stowaway init --dry-run
stowaway init
```

The built-in patterns cover `.env`, `.env.local` and `.env.*.local`.
[Customize discovery](docs/files.md) with `.worktreeinclude` or use `add` for
specific files and folders. To receive managed paths without discovering
new ones, run `stowaway pull`.

## Check a worktree without changing it

Run `stowaway` or `stowaway status` for a local overview here and below.
Use `status --issues` to focus on items that need attention.

```sh
stowaway status .env       # See how edits are shared and what you can do
stowaway status .env -w    # Compare the same path in known worktrees
stowaway diff --stat       # Count changes without printing file contents
```

Only `-w` (`--worktrees`) asks status to inspect other registered worktrees.
An offline worktree is marked unavailable. An active link or identical copy
produces no diff. Text comparisons use `/usr/bin/diff` with private temporary
files removed on return. See [shell completion](docs/integrations.md#shell-completion).

## More workflows

- [Choose manual updates or automatic delivery](docs/configuration.md), including when a worktree comes back online.
- [Share a skills directory and pause it for an experiment](docs/files.md#share-a-skills-directory).
- [Keep separate environments in named stores](docs/storage.md).
- [Restore a broken link or recover after an interruption](docs/recovery.md).
- [Enable Git, Bash, VS Code, Claude Code or Arc integrations](docs/integrations.md). All are optional.
- [Use the JSON interface](docs/json.md) or [build and test v2](CONTRIBUTING.md).
