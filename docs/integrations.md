# Set up integrations

Run `stowaway integrations` to see what's available and what's installed.
To change one choice without sharing files, use an integration's full name.

```sh
stowaway integrations install git.worktree
stowaway integrations remove git.worktree
```

Removing a hook leaves existing files and links in place. For shell and editor
setup, see [Bash reminders](../integrations/shell/README.md) and [VS Code](../integrations/editors/vscode/README.md).

## What init asks

In a terminal, `stowaway init` offers the current version control system's
worktree hook first, then other enabled [plugins](plugins.md#worktree-integration)
in priority order, followed by Bash and VS Code. It skips unavailable integrations.
For example, if `code` is missing from your `PATH`, the question about VS Code
can appear next time you run `init` after installing the command.

After you decline or successfully install an integration, Stowaway remembers
that you answered. Removing it keeps it off. The Git answer follows the
[local repository ID](plugins.md#project-detection) across moves, remote
changes and linked worktrees. A separate clone gets its own question,
even when it shares files with the original.
Other answers apply to your user account.

`stowaway init --yes` accepts new eligible plugin hooks, including user-wide
ones. Previous decisions still apply. In a terminal, Bash and VS Code still
ask for confirmation. [Non-interactive runs and JSON output](json.md#change-files)
skip all questions and only install plugin hooks when you supply `--yes`.
Use `--dry-run` to preview without installing anything or saving answers.

## Automatic restore in Git

With `git.worktree` installed, `git worktree add` restores missing links before
returning. It uses the same [store selection](storage.md#choose-a-store) and
file checks as running `stowaway` at the root. Local files stay in place.
Even if you ran `init` in one service, **the hook can expose shared files
from the entire repository, including secrets, to code in the new worktree**.

Git runs the hook on the initial checkout of a linked worktree. Branch
switches, clones and `worktree add --no-checkout` skip restoration. Worktree
managers that trigger the same Git event work automatically.

Keep `stowaway` on your `PATH` and use absolute entries outside the checkout.
If you use Git `ignore.command`, review the command before restoring manually.
It could run code from the new checkout, so the hook skips automatic restore.

Stowaway uses a named repository hook when Git supports it. On older Git,
it installs a `post-checkout` script in the shared hooks directory if free.
If you already use that hook or `core.hooksPath`, the installer leaves them
alone and prints a call for your existing handler. If restoration fails,
Git keeps the new worktree. Read the warning and run `stowaway status` there
to inspect the links.

[Back to Stowaway](../README.md#integrations)
