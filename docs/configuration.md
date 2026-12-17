# Decide when a worktree receives changes

Set the receiving policy in the worktree that should use it. It applies to
the entire worktree, even when set from a service subdirectory.

```sh
stowaway config
stowaway config sync manual
stowaway config sync
stowaway config --unset sync
```

The last command restores inheritance. To change the fallback for all your
worktrees, run `stowaway config --global sync safe`. A local setting always
wins, including an explicit `safe`. The source shown by `config` is `local`,
`global` or `default`. Changing a setting does not synchronize files.

## Choose a mode

| Mode | On publication from another worktree |
| --- | --- |
| `manual` | Wait for a manual pull. |
| `safe` (default) | Receive changed publications into existing clean copies. Skip missing paths. |
| `auto` | Also receive missing and newly managed paths. Try a clean text merge when both copies changed. |

All modes allow manual pushes and pulls. Active symlinks always share the
same underlying content. A change to the link strategy can also reach
eligible peers. A paused path stays paused.

To set a local preference while preparing a worktree, preview
`stowaway init --sync=auto --dry-run`, then run `stowaway init --sync=auto`.
Later `init` calls without `--sync` keep the preference or inheritance.
With [creation or entry hooks](integrations.md), only `auto` receives files
at those events. Reload changed files before saving an old editor buffer.

## Catch up after a missed push

`stowaway push .env` publishes only that path and tries known local receivers.
Each receiver has its own outcome. A failed delivery leaves a successful
publication in place. Stowaway does not start a daemon, mount a worktree,
queue retries or send changes across machines.

After `add`, or if a receiver was offline, repeat `stowaway push .env`.
Even when the sender is already clean, `auto` receivers can catch up.
`safe` receives only changed publications. In any mode, open a missed
worktree and run `stowaway pull .env`. A lost [address cache](storage.md)
can limit delivery until worktrees register again.

## When both copies changed

During a push, Stowaway can temporarily use the previous shared file as
the common ancestor for an `auto` receiver. Its hash must match that
receiver's last synchronized version. Stowaway uses `git merge-file`
for regular UTF-8 text files with unchanged permissions. It installs only
a clean result. Local differences remain unpublished.

A conflicting merge, missing Git, a binary file, a changed directory or
an unavailable ancestor leaves the receiver's edits in place. A later
entry or repeated push cannot reconstruct a lost ancestor. Follow the
[conflict guide](recovery.md) to choose a version.
