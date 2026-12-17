# Project detection

## Git

Run Stowaway inside a Git worktree. The Git CLI must be on `PATH`.
The repository's `origin` identifies the project. Common SSH and HTTPS
forms for the same host and repository can share one store. For example,
`git@example.org:team/app.git` and `https://example.org/team/app` identify
the same project. Clones with local filesystem origins use the repository
path. Changing the origin can change which project Stowaway sees.

Without an origin, Stowaway records a local project UUID in the common
Git configuration as `stowaway.v2id` when you initialize the project.
Linked worktrees share that identity. Their worktree IDs, settings, bases
and pauses live separately. Switching branches keeps them.

Use `stowaway status` from the same subdirectory of each worktree to
compare path and store selection. Use `stowaway status --json` for explicit
store names. A shared origin is meaningful even across independent clones,
so connect only trusted repositories.

## Arc VFS

The [Arc resolver](../integrations/arc/resolve) is a separate executable.
Install it from the same checkout as the CLI in a fresh profile with
Python 3 and the Arc CLI available. From the Stowaway source root, run

```sh
plugin="${XDG_CONFIG_HOME:-$HOME/.config}/stowaway-v2/plugins/arc"
mkdir -p "$plugin"
install -m 700 integrations/arc/resolve "$plugin/resolve"
```

Check the destination before installation. The command replaces any existing
resolver there. Only install trusted code. Stowaway tries this resolver before
Git. Remove the [Arc creation hook](../integrations/arc/README.md) before
disabling the resolver by moving it out of that location.

Mount a test worktree yourself. Ensure `.cache/stowaway/v2` is ignored
by Arc, untracked and writable only by its owner. Keep its parent directories
free of symlinks. Use `stowaway init --dry-run` inside one service to check
selection. Verify the preview before `stowaway init`.

The resolver checks `arc root` and `arc info --json --mount`. The repository
identifies the project. The mount ID guards a running operation against
a remount. The resolver also checks tracked paths through `arc ls-files`
and enumerates candidates through `arc status`. Stowaway checks ignore
rules and keeps the private state area outside user selections. If a
mount is unavailable or changes, verify the mount before retrying.
Stowaway does not mount repositories.
