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
`unlink --keep` does not trigger a reminder just because you edited it.

## Paths and globs

Paths in the output are relative to the directory where you ran the command.
Use `stowaway status <file>` for one file’s details and
`stowaway <command> --help` for syntax. A bulk restore can report both
successful changes and failures. Review the individual outcomes before retrying.

For example, `stowaway link 'services/*/.env.local' .env` selects matching
local files and an explicit path. Overlapping inputs count once. Use `*`, `?`
or bracket classes within a component and `**` to search across directories.
Match leading dots explicitly. Glob expansion skips directory symlinks.
With `--use-shared`, a file pattern also finds stored files missing locally.
`status` and `diff` match quoted patterns against known paths.
Each link pattern must match. Explicit selections are checked for conflicts and
ignore rules before linking. Enter a directory to restore its missing links.

Stowaway checks version control even when a file matches an ignore rule.
Tracked files stay untouched, including files deleted from disk but still
in the index. Neither `--use-local` nor `--use-shared` overrides this check.

## Directories

| Selection | Effect |
| --- | --- |
| `stowaway link .claude/commands` | Detect the type and link one path |
| `stowaway link .claude/commands/` | Link the directory as a single tree |
| `stowaway link '.claude/*/'` | Link each matching immediate subdirectory as a separate tree |
| `stowaway link '.claude/commands/**'` | Link matching files individually |

A whole directory can be empty. It must be ignored both as a directory and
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
`stowaway unlink --keep .claude/commands`.

## Choosing a version

After `stowaway unlink --keep .env`, changes stay here. Run `stowaway link .env`
to reconnect. When the versions differ, inspect them with `stowaway diff .env`.
The output can reveal secrets. Choose one of these actions.

- To keep your edits and update every linked copy, run `stowaway link .env --use-local`.
- To discard local edits and use the shared file, run `stowaway link .env --use-shared`.

For a detached directory, `stowaway diff .claude/commands` summarizes changes
from the shared tree to the local one. Use `stowaway diff .claude/commands/review.md`
to inspect one file present on both sides. **Either direction replaces the
entire destination tree, including any files unique to it.** There is no merge.

Omit paths to apply either direction to all ignored files and directories already in the
selected store under this directory. Both modes restore missing links.
To share new files by pattern, run `stowaway link` separately.
Preview the scope before replacing files.

```sh
stowaway link --use-shared --dry-run
stowaway link --use-local --dry-run
stowaway link --use-shared 'services/*/.env' --dry-run
```

## External symlinks

Both direction flags protect links managed by other tools, even inside a
directory being replaced. With no paths, `link` skips protected entries.
Selecting one by path or glob reports why it cannot be replaced.

To allow replacement, add `--replace-symlinks` to a direction flag. Preview
one path first, especially when another tool maintains the link.

```sh
stowaway link .env --use-shared --replace-symlinks --dry-run
```

For an external link, `--use-local` imports its target contents and
`--use-shared` redirects it to an existing shared version. Both replace the
link in this working copy and leave the external target intact.
Within a tree, permission to discard nested links applies only to the tree
being replaced. Stowaway still refuses to copy a tree containing links.
`stowaway diff` can read external targets and reveal secrets outside the project.

[Back to Stowaway](../README.md)
