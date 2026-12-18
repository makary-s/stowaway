# Resolve conflicts and recover files

Start in the affected directory. These commands do not change files.

```sh
stowaway status
stowaway doctor
stowaway diff .env
```

View diffs privately. They can contain the full contents of both files.
Preserve any version you may need in a private location outside the managed
tree before making a choice. There is no general undo history.

## Read the status of a copy

| Status | Meaning | Next step |
| --- | --- | --- |
| `clean` | The two copies agree. | No content update needed. |
| `modified` | Only your local copy changed. | Keep editing or run `stowaway push .env`. |
| `outdated` | The shared copy changed. | Run `stowaway pull .env`. |
| `missing` | The path is absent here. | A regular pull can restore it. |
| `conflict` | Both versions differ from the last synchronization and each other. | Review both before choosing a version. |
| `private` | A file exists without a trusted base. | Keep it separate or explicitly accept the shared copy. |
| `forgotten` | The old registration is gone or no longer matches. | Preserve local data and inspect the project, store and generation. |
| `blocked` | Stowaway could not verify the operation. | Check the reported error, permissions, tracking and path boundaries. |

A private file stays private even if its bytes match the shared version.
This includes an existing file copied into a new worktree by another tool.
To keep local values, save a private backup, restore the intended shared
copy, then reapply the selected edits.

## Choose a version

For a conflict on a bound copy, choose **one** direction.

| Keep | Preview | Apply |
| --- | --- | --- |
| Shared file, discarding local changes | `stowaway restore .env --dry-run` | `stowaway restore .env` |
| Local file, replacing the shared version | `stowaway push .env --use-local --dry-run` | `stowaway push .env --use-local` |

To combine changes yourself, preserve both versions and prepare the desired
file locally. Review it before publishing with `--use-local`. The next push
can affect other worktrees. `--force` only overrides the ignore check.

## Reconnect a foreign link

If `stowaway` reports a foreign link, check its destination first. The overview,
`-w`, hooks and bulk operations leave the external file unread. For an active
shared file, `stowaway status .env` reads the directly linked regular file to
compare contents and permissions. It shows both paths without printing values.
Use `stowaway diff .env` privately or `stowaway diff .env --stat` for counts.

If both versions match, `stowaway pull .env` reconnects this worktree.
If they differ, preview either choice with `--dry-run`.

| Version to keep on the live link | Command | Effect |
| --- | --- | --- |
| External | `stowaway push .env --use-local` | Publish the external file and its permissions to every active link and reconnect here. |
| Shared | `stowaway restore .env` | Reconnect here without reading or changing the external file. This also works when its target is missing. |

Both choices leave the original external file in place. Name a single path
explicitly. Quote patterns or use `--literal` for file names with glob characters.
Do not publish an external file unless you trust its destination and contents.

## Recover a broken link

After `link off`, an unavailable worktree may still point to the retired
target. Return to that worktree and run

```sh
stowaway doctor skills
stowaway doctor --fix skills --dry-run
stowaway doctor --fix skills
```

`stowaway pull skills` can perform the same repair. The target must belong
to the recorded object and have been retired when switching to copies.
Automatic repair leaves foreign links and links to forgotten or replaced objects
alone. A [paused copy](files.md#share-a-skills-directory) needs `link resume`.

## After an interruption

1. Stop other writers and reload files from disk. Keep any reported
   `.stowaway-…/entry` backup. A replacement may have reached disk before
   its synchronization record was updated.
2. Run `status` and `doctor`. If the copies agree, repeat the interrupted
   pull or push to record the common version. If they differ, inspect the
   diff before choosing one. Check each path in a batch separately.
3. For an interrupted switch back to copies, inspect both versions first.
   Retry `stowaway link off skills --yes` if they agree. If the live target
   and prepared copy differ, `--use-shared` on that retry keeps the live
   version and saves the previous copy separately in the store. Check the
   reported recovery path.

If a worktree ID or binding disappeared, avoid copying metadata from
another worktree. Preserve private files and inspect the [store](storage.md).
For a stale binding, a fresh worktree gives you a separate identity. Pull
into a missing path there, compare the result with your backup and reapply
the edits you need. Reusing the same pathname does not restore ownership.
