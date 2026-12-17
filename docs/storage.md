# Stores and worktree state

## Keep environments separate

A project starts with a store called `default`. To keep test settings
separate, start in a worktree where the path is unbound and contains the
settings you want to register.

```sh
stowaway add --store=test .env
stowaway status --json
```

In a fresh worktree, receive the test version with
`stowaway pull --store=test .env`. To make `test` the project default
for unbound paths, run `stowaway store test`. Change it back with
`stowaway store default`.

An existing binding keeps its store. Changing the default does not rewrite
files or transfer ownership. Different paths in one worktree can belong to
different stores. An explicit `--store=NAME` selects a store for the command.
If an existing binding disagrees, inspect it instead of forcing a switch.
Store names begin with an ASCII letter or digit and can also contain
periods, underscores and hyphens.

## Where files live

The table shows default paths. Set absolute `XDG_DATA_HOME`, `XDG_CONFIG_HOME`
or `XDG_CACHE_HOME` to relocate their respective roots. Keep the shared
data directory outside worktrees.

| Location | Contents |
| --- | --- |
| `~/.local/share/stowaway-v2/<project>/<store>/` | Store ID and current shared objects. The project's `.default` selects the default store. |
| `<git-dir>/stowaway/v2/` | Private state of one Git worktree. Find its Git directory with `git rev-parse --absolute-git-dir`. |
| `<arc-root>/.cache/stowaway/v2/` | Private state in an active Arc VFS mount. |
| `~/.config/stowaway-v2/sync` | Global receiving preference. |
| `~/.cache/stowaway/worktrees/<project>/<worktree-id>` | Last known address used for delivery. |

The store holds `files/<path>/.stowaway/generation` and the current data
at `copy` or `live-<uuid>/data` under that directory. Each activation gets
a fresh link target. Records under `retired/` identify previous targets.
A later registration of the same name gets a new generation.

The private worktree directory contains `id`, an optional `sync` override
and `files/<path>/.stowaway/state.json` for each binding. A binding records
the project, store ID, generation, worktree ID and synchronization base.
The base normally holds a hash, with special values for pauses and interrupted
updates. Stowaway keeps no general version history. Back up sensitive data
separately. Shared content is stored locally in its original form.

## The cache is disposable

A cache entry helps find a receiver. Stowaway checks the actual worktree
before writing. Removing the cache limits automatic delivery until local
operations register the addresses again. Manual work still works.

Move a worktree together with its state and run a successful local operation
there to refresh the address. If two live worktrees present the same UUID,
Stowaway flags the cache entry and suspends automatic delivery. Preserve
private edits and separate the copies using a fresh checkout with its own
identity before clearing the ambiguous entry. See [recovery](recovery.md).
