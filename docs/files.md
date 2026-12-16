# Inspect and select files and directories

The CLI uses color for interactive output. Set `NO_COLOR=1` for plain text.
`stowaway status` shows one tree with a legend above it. Working external
symlinks appear as local paths with an arrow to their target. Filter the tree
with `stowaway status --type local` or `stowaway status services/ --type missing,broken`.
Types are `linked`, `local`, `missing`, `broken` and `other` (special files or
inspection errors). Shared directories appear once with a trailing slash.
Counts and the silent check respect the filter.

`stowaway status --issues` shows only the paths counted under **Need attention**.
Combine it with a directory, glob or `--type` to narrow the results.
For scripts, `stowaway status --issues --quiet` returns 0 if any matching path
needs attention and 1 if none do. A local file kept with
`drop --keep` does not trigger a reminder just because you edited it.

## Paths and globs

Paths in the output are relative to the directory where you ran the command.
Write paths without `..` components. A symlink before `..` can change which
file the path refers to.
Use `stowaway status <file>` for one file’s details and
`stowaway <command> --help` for syntax. A bulk restore can report both
successful changes and failures. Review the individual outcomes before retrying.

Commands take precedence over filenames. For example, `stowaway status`
shows the project status. To share a file named `status`, run
`stowaway ./status` or `stowaway -- status`. Use the same syntax for any
first path without a dot, slash or glob character, such as `./secrets`.
Place flags before `--` and paths after it.

For example, `stowaway 'services/*/.env.local' .env` selects matching
local files and an explicit path. Overlapping inputs count once. Use `*`, `?`
or bracket classes within a component and `**` to search across directories.
Match leading dots explicitly. Glob expansion skips directory symlinks.
An exact local or stored name takes precedence over a pattern. For example,
`stowaway --use-shared 'cfg[1]/'` selects only `cfg[1]/` when that folder exists
locally or in the selected store. Use `--literal` to disable patterns entirely.
With `--use-shared`, patterns also find missing individually shared files.
They skip the contents of shared directories. Use a trailing slash to match
the directories themselves.
`status` and `diff` match quoted patterns against known paths.
Each explicit glob must match. Explicit selections are checked for conflicts and
ignore rules before linking. Enter a directory to restore its missing links.

Stowaway checks version control even when a file matches an ignore rule.
Tracked files stay untouched, including files deleted from disk but still
in the index. For a path inside a nested Git repository, Stowaway checks
both the outer and nested Git indexes. Neither `--use-local` nor `--use-shared`
overrides this check.

## One-time ignore exceptions

Use `--force` to share an untracked path outside the ignore rules.
**Version control may show the resulting symlink as a change.** Check
`stowaway status --issues` before staging files.

```sh
stowaway --force .settings --dry-run
stowaway --force .settings
```

Give one or more exact paths. Quote names containing glob characters and
use `--literal`. Run `--prune` separately. The flag only bypasses ignore
rules. Tracked files, protected metadata, external links and conflicting
versions retain their usual safeguards.

The exception lasts for one command. In another working copy, repeat
`--force` or update the ignore rules. To restore only that missing link,
run `stowaway --force --restore-only .settings`. With no paths, `stowaway --force`
restores missing links from the selected store under the current directory.
It leaves local files alone and never shares new matches. Preview the full
selection with `stowaway --force --dry-run`. Ordinary restore, `init` and
worktree hooks continue to respect ignore rules.

## Directories

| Selection | Effect |
| --- | --- |
| `stowaway .claude/commands` | Detect the type and link one path |
| `stowaway .claude/commands/` | Link the directory as a single tree |
| `stowaway '.claude/*/'` | Link each matching immediate subdirectory as a separate tree |
| `stowaway '.claude/commands/**'` | Link matching files individually |

A whole directory can be empty. By default, it must be ignored both as a directory and
as the symlink that will replace it. The project plugin must be able to
confirm that version control tracks nothing inside it. Share individual
ignored files instead if the directory also contains tracked files.

The tree to be shared may contain ordinary files and directories only.
Stowaway refuses the whole directory if it contains `.git`, `.stowaway` or
metadata reserved by your project plugin.
Stowaway rejects overlapping shares, including an attempt to share a
parent of an individually shared file. Once linked, all changes under that
directory are shared, including new files, renames and deletions. To edit a
file privately, first detach the whole tree with
`stowaway drop .claude/commands --keep`.

## Choosing a version

After `stowaway drop .env --keep`, changes stay here. If the versions match,
run `stowaway .env` to reconnect. If they differ, compare them with
`stowaway diff .env`. The comparison shows changes in permissions and
contents from the shared file to the local copy. The output can reveal
secrets. You can keep both versions separate or choose one of these actions.

- To keep your edits and update every linked copy, run `stowaway .env --use-local`.
  This also publishes permission changes, even when the file contents match.
- To discard local edits and use the shared file, run `stowaway .env --use-shared`.

For a detached directory, `stowaway diff .claude/commands` summarizes changes
from the shared tree to the local one. Use `stowaway diff .claude/commands/review.md`
to inspect one file present on both sides. **Either direction replaces the
entire destination tree, including any files unique to it.** There is no merge.

Both `--use-local` and `--use-shared` require explicit paths or quoted globs.
Preview the selection before replacing files.

```sh
stowaway .env --use-local --dry-run
stowaway 'services/*/.env' --use-shared --dry-run
```

## External symlinks

Both direction flags protect links managed by other tools, even inside a
directory being replaced. `stowaway init` skips protected entries.
Selecting one by path or glob reports why it cannot be replaced.

To allow replacement, add `--replace-symlinks` to a direction flag. Preview
one path first, especially when another tool maintains the link.

```sh
stowaway .env --use-shared --replace-symlinks --dry-run
```

For an external link, `--use-local` imports its target contents and
`--use-shared` redirects it to an existing shared version. Both replace the
link in this working copy and leave the external target intact.
Within a tree, permission to discard nested links applies only to the tree
being replaced. Stowaway still refuses to copy a tree containing links.
`stowaway diff` can read external targets and reveal secrets outside the project.

[Back to Stowaway](../README.md)
