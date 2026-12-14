# Inspect and select files

The CLI uses color for interactive output. Set `NO_COLOR=1` for plain text.
`stowaway status` shows one tree with a legend above it. Working external
symlinks appear as local files with an arrow to their target. Filter the tree
with `stowaway status --type local` or `stowaway status services/ --type missing,broken`.
Types are `linked`, `local`, `missing`, `broken` and `other` (directories, special
files or inspection errors). Counts and the silent check respect the filter.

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
With `--use-shared`, a pattern also finds stored files missing locally.
`status` and `diff` match quoted patterns against known paths.
Each link pattern must match. Explicit selections are checked for conflicts and
ignore rules before linking. Enter a directory to restore its missing links.

## Choosing a version

After `stowaway unlink --keep .env`, changes stay here. Run `stowaway link .env`
to reconnect. When the versions differ, inspect them with `stowaway diff .env`.
The output can reveal secrets. Choose one of these actions.

- To keep your edits and update every linked copy, run `stowaway link .env --use-local`.
- To discard local edits and use the shared file, run `stowaway link .env --use-shared`.

Omit paths to apply either direction to all ignored files already in the
selected store under this directory. Both modes restore missing links.
Both modes also honor `auto_share` unless you pass `--no-auto-share`.
Preview the scope before replacing files.

```sh
stowaway link --use-shared --dry-run
stowaway link --use-local --dry-run
stowaway link --use-shared 'services/*/.env' --dry-run
```

For a symlink to an external regular file, `--use-local` imports the target contents and `--use-shared`
redirects the link to an existing shared file. Both leave the external target
intact. `stowaway diff` follows external links to regular files, so its output
may include secrets from outside the project. Add `--dry-run` to `link` or
`unlink` to preview changes.

[Back to Stowaway](../README.md)
