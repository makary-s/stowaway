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

Other working copies can have broken links until you visit them. Creating
the same kind of object again at the same path reconnects surviving links.
Sharing an individual file or a subfolder inside a forgotten folder leaves
the old folder link broken. Writing through a broken file link can also
recreate the shared file.

Run `stowaway status --type broken` to inspect broken links. Preview cleanup
with `stowaway --prune --dry-run`. Removing `--dry-run`
also restores missing files. Limit cleanup to
one path with `stowaway .env --prune`. Stowaway checks the store, project,
relative path and target before cleanup. Forget retains the `path` record
so Stowaway can find broken links without scanning the whole working copy.
Sharing `config/item` leaves an old file link to `config` broken. After
forgetting `config/item`, you can share a file named `config` again.
If a storage directory disappears, restore access before cleaning up links.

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
