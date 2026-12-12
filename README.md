# stowaway

Share selected ignored files across working copies using local symbolic links.
Each project has its own files in each named store.

## Build and install

Build the standalone macOS or Linux executable with Go 1.26.1 or later.
The Bash hook is embedded at build time.

```sh
CGO_ENABLED=0 go build -o dist/stowaway .
./dist/stowaway --help
```

To put the binary on your PATH, link it from a directory on your PATH.
For example, if you use `~/.local/bin`, run these commands once from the repository root.
Rebuilding updates the linked command.

```sh
mkdir -p "$HOME/.local/bin"
ln -s "$PWD/dist/stowaway" "$HOME/.local/bin/stowaway"
```

Run the checks on disposable data from the repository root.

```sh
go test ./...
for suite in tests/check-*.sh; do bash "$suite" || exit 1; done
for suite in tests/check-*.py; do python3 "$suite" || exit 1; done
```

The CLI uses color for interactive output. Set `NO_COLOR=1` for plain text.
The silent `status --needs-attention` probe returns 0 when a path needs
attention and 1 when everything is clear.

## Configure

With no configuration, stowaway uses its built-in Git plugin and reads
`.gitignore`. Git clones with the same normalized origin share an ID. With
no origin, the common Git directory identifies linked worktrees and isolates
independent repositories. Changing origin can change which snapshots are visible.

To enable Arc, install the shipped plugin from the stowaway source directory:

```sh
config_dir="${XDG_CONFIG_HOME:-$HOME/.config}/stowaway"
mkdir -p "$config_dir/plugins"
cp plugins/arc.yaml plugins/arc-resolve "$config_dir/plugins/"
```

Set the following in `$config_dir/stowaway.yaml`:

```yaml
plugins: [arc]
```

The list sets the order for user plugins. If Arc recognizes the current directory,
it uses the mount root, the repository reported by `arc info --json --mount`,
and `.arcignore`. The shipped Arc resolver requires Python 3. Outside an Arc
mount, stowaway tries the next plugin and finally built-in Git. Git requires
no files in the config directory. Set `enableBuiltinPlugins: false` to use
only the plugins listed in your config.

Each name refers to `plugins/<name>.yaml` under the config directory. For
example, `plugins/arc.yaml` contains:

```yaml
resolver: ["./arc-resolve"]
ignore:
  files: [".arcignore"]
```

A resolver runs in the current directory and receives its absolute path as the
last argument. A relative executable such as `./arc-resolve` is resolved from
the plugin YAML directory. On success, print a JSON object with a stable project
`id` and absolute `root` and exit 0. Exit 1 declines the directory so the next
plugin can try it. Other exit codes, an invalid result or a launch failure stop
the command. The first matching plugin supplies both identity and ignore rules.
The existing standalone `project.resolver` form remains available for custom configurations.

For each candidate, matching starts at the repository root and continues down
to the file's parent. Each ignore file applies relative to its own directory.
Files at the same level are combined in config order. Missing names are skipped.
Directory exclusions and negations follow gitignore semantics. A rule for a
directory does not require enumerating its contents. Alternatively,
`ignore.command` runs once at the repository root and prints root-relative
rules. Use only one ignore source.

File commands operate in the current directory and below it. A snapshot is
identified by its repo-relative path, so rules and identity for that path stay
the same when running in a parent directory. Siblings can use different stores.
From the parent, `status` shows their targets. To sync one subtree, enter it
first; ambiguous syncs fail before changing links.

## Upgrading the previous Arc resolver

The old resolver used IDs such as `arcadia/data-ui/cloud-crm` with paths
relative to that project. The Arc plugin uses `arcadia` with repository-relative
paths such as `data-ui/cloud-crm/.env`. Switching from the old resolver selects the new
namespace. If you have existing snapshots, keep your previous resolver and
its executable at a stable path during migration. The CLI does not move your
snapshots or retarget existing links as a side effect of reading a config.

## Commands

File commands group paths by outcome. A batch that changes some files and encounters
a conflict reports both. Paths in each group are relative to the directory where
you ran the command. Use `stowaway status <file>` for one file’s details and
`stowaway <command> --help` for its syntax.

| Command | Effect |
| --- | --- |
| `add [--force] <file-or-glob>...` | Save ignored files and link them to their snapshots. Report added and already connected paths relative to the current directory. |
| `sync [--force]` | Restore missing links. With `--force`, replace eligible local files and redirect external file links to the stored snapshots. |
| `detach [file]` | Replace a managed link with an independent file. With no path, detach all connected files under the current directory. |
| `attach [file]` | Reconnect a detached file. With no path, reconnect eligible detached files. Differing contents are a conflict. |
| `apply <file>` | Materialize a snapshot as an ordinary file. Refuse symlinks and differing files. |
| `remove <file>` | Exclude the path from future syncs. Keep existing links and snapshots. |
| `prune --dry-run` / `prune --dangerous` | Preview or delete removed snapshots unused by this working copy. Other mounts are the developer's responsibility. |
| `status [file]` | Show effective storage name, path and local file state. |

For example, `stowaway add 'services/*/.env.local' .env` expands the quoted
pattern inside stowaway and includes the explicit file. Overlapping inputs are
counted once. Use `*`, `?`, or bracket classes within a component and `**`
to search across directories. A leading dot must be matched explicitly.
Directory symlinks are skipped during wildcard traversal. Each pattern must match. The whole selection is checked for ignore
eligibility and conflicts before the first file is linked.

When `add` finds conflicts, it lists the affected paths and exits before adding
any files. For an external symlink the report identifies its current target,
the destination snapshot, and whether that snapshot would be created, reused
or overwritten.

With `add --force`, the working version wins. A symlink to a regular file can
be imported: stowaway copies the target's contents and redirects the working
link to the snapshot. The external source remains independent. Overwriting an
existing snapshot updates what every working copy linked to it sees. Broken
links, directories and paths outside the ignore rules still block the whole batch.

With `sync --force`, the stored version wins. Replacing a regular working file
discards its local contents. Redirecting an external symlink leaves its target
file in place. The command reports these outcomes separately. Detached paths,
paths excluded by `remove`, and paths outside the ignore rules are skipped.
Directories, special files and broken links are reported as conflicts; other
eligible paths still sync. The usual subtree and storage selection rules apply.

Glob discovery runs before taking the writer lock. Pressing Ctrl+C during
discovery or validation leaves the selected files untouched. During a batch
write, SIGINT or SIGTERM finishes the current file, prints the completed paths
and stops. Repeat the command to continue. Exit codes are 130 for SIGINT and
143 for SIGTERM.

Concurrent writers use a nonblocking OS lock on the persistent regular file
`.stowaway/writer.lock` in the storage directory. The kernel releases the lock
when the process exits, including after SIGKILL. Leave that file in place.
An empty **directory** of the same name belongs to an older version; remove
it only after confirming that no legacy writer is running.

A forced kill cannot print a summary or finish cleanup. The CLI stages a
complete entry before replacing an existing file or link via atomic exchange.
If the filesystem refuses exchange, the command reports the error and keeps
the working entry. A private staging directory can remain after a forced kill.

After interruption, inspect `status` and repeat the original operation for
unfinished paths. An interrupted storage switch attempts rollback on
SIGINT or SIGTERM. After a forced kill, use `storage switch <name> --force`
to finish redirecting mixed links. Check the target store first.
Never use `add --force` to repair an unknown local file automatically.
It overwrites the shared snapshot. When another program changes a path
during replacement and rollback cannot safely complete, the error identifies
the retained entry. Preserve it until you have compared the versions.

`add`, `sync`, `remove` and `apply` take a single optional
`-s <store>` or `--storage <store>`. For example, `stowaway sync -s dev`
connects a fresh copy. A store is inferred from connected links; a copy with
none uses the default. To redirect links in a subtree containing multiple stores, use an explicit forced switch.

```sh
stowaway storage create dev
stowaway storage clone dev experiment
stowaway storage rename experiment sandbox
stowaway storage set-default dev
stowaway storage switch sandbox
stowaway storage switch dev --force
```

Switch only redirects existing managed links. Run sync explicitly to restore
additional files. Rename preserves existing link targets. The default data
directory is `$XDG_DATA_HOME/stowaway` or `~/.local/share/stowaway`.
`status` gives the physical path to a named store. Project IDs occupy one
encoded path component. Keep the data directory outside your working copies.

Use `stowaway shell-hook --on` or `stowaway shell-hook --off` to manage the hook in `~/.bashrc`.
The optional [Bash hook](shell/README.md) prints `stowaway status` when a
branch switch leaves files needing attention.
