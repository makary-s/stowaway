# Broken links and interrupted commands

## Forget a shared file or directory

`stowaway drop .env` removes the link here. Run `stowaway` to restore it.
Without paths, `stowaway drop` removes all managed links under the current
directory. Use `--keep` to replace each link with a private copy.

`stowaway drop .env --forget` also deletes the shared version, which may be
the last copy. Preview with `stowaway drop .env --forget --dry-run`.
Forgetting requires explicit paths and can address a stored object even when
its local link is absent. Ordinary local files are preserved. If a retained copy
matches your [configured patterns](configuration.md#choose-files-by-pattern)
and no other store has that path, the next `stowaway init` can share it
again. Run `stowaway` to restore only.

**For a directory, `--forget` removes the entire shared tree.** Preview
`stowaway drop .claude/commands --keep --forget --dry-run` before keeping
an independent copy here. If someone added symlinks or special files inside
the shared tree, move them out before using `--keep` or `--forget`.

Links in other working copies break when you forget a path. Stowaway
removes the directory containing the link target, so an ordinary write
through a broken link cannot recreate the shared file.

**Sharing the same path again in the same project and store reconnects
surviving links, even when the type changes.** For example, if you forget
a file named `config` and later share a folder named `config`, the old
link opens that folder. Sharing just `config/item` leaves the old link
to `config` broken. Likewise, sharing a parent folder leaves a forgotten
child's link broken.

## Remove broken links

Run `stowaway status --type broken` to inspect broken links. If a storage
directory has disappeared, restore access before cleaning up links.
Stowaway checks the project, store, relative path and exact link target
before removing a link.

| Command | Effect |
| --- | --- |
| `stowaway --prune --dry-run` | Preview cleanup and restoration under the current directory |
| `stowaway --prune` | Remove eligible broken links and restore missing shared paths |
| `stowaway --prune .env` | Remove only the broken link at `.env` |
| `stowaway --prune 'config*/'` | Remove matching broken links to folders |
| `stowaway --prune 'config*'` | Remove matching broken links to files |

Stowaway uses [the last known type](storage.md#where-files-live) to match
broken links. When the type is unknown, bulk cleanup and globs skip that
link. Give its exact path without a trailing slash, for example
`stowaway --prune ./config`.

After `--merge`, another working copy can still have individual links into
the shared directory. If you delete a file there or forget the merged
folder, you can preview and remove the old link in that working copy.

```sh
stowaway --prune --dry-run .settings/config
stowaway --prune .settings/config
```

## Interruptions and recovery

Stowaway expands explicit globs before taking the writer lock.
It searches for configured patterns under the lock when writing with `stowaway init`.
Interrupting selection before the first write leaves working files untouched. During a batch
write, SIGINT or SIGTERM finishes the current file or directory, prints the completed paths
and stops. Repeat the command to continue. Exit codes are 130 for SIGINT and
143 for SIGTERM.

Concurrent writers use a nonblocking OS lock on the persistent regular file
`.stowaway/writer.lock` in the storage directory. The kernel releases the lock
when the process exits, including after SIGKILL. Leave that file in place.
The lock covers Stowaway writers only. Pause other programs editing the
directory before replacing a whole tree.

A forced kill cannot print a summary or finish cleanup. The CLI stages a
complete entry before replacing an existing file or link via atomic exchange.
If the filesystem refuses exchange, the command reports the error and keeps
the working entry. A private staging directory can remain after a forced kill.

If `--merge` stops while combining files into a directory, pause edits and
run `stowaway` in the original working copy. Keep `.stowaway/union.json`
and private staging directories in place. The journal records paths and
fingerprints of the local directory, shared files and merged tree. Stowaway
checks the remaining inputs and finishes missing steps under the writer lock.
`status` and `--dry-run` report the interruption without resuming it.

If a fingerprint changed, back up both versions before restoring the original
contents and permissions and retrying. Until recovery completes, Stowaway
blocks writes to that project, store administration and further directory
merges. Other working copies can still edit files through existing links.

If `--forget` stops while removing a merged folder and its redirects,
keep `.stowaway/forget.json` in the data directory. Pause edits and run
`stowaway` in the same project. The next write there resumes the removal.
Check `stowaway status` in each affected working copy before pruning links.

If Stowaway reports an unfinished [Git project merge](storage.md#merging-git-projects),
pause edits in both repositories. Run `stowaway` in the repository where the
merge started to resume it. Leave `.stowaway/projects.json` in place. It
records the pending merge. Keep old link targets intact.
If files changed during the interruption, back up your edits before restoring
the original versions and retrying.

After interruption, inspect `status` and repeat the original operation for
unfinished paths. An interrupted storage switch attempts rollback on
SIGINT or SIGTERM. After a forced kill, use `storage switch <name> --force`
to finish redirecting mixed links. Check the target store first.
Never use `--use-local` to repair an unknown local file automatically.
It overwrites the shared snapshot. When another program changes a path
during replacement and rollback cannot safely complete, the error identifies
the retained entry. Preserve it until you have compared the versions.

[Back to Stowaway](../README.md)
