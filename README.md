# stowaway

Share selected ignored files across working copies using local symbolic links.
Each project has its own files in each named store. On the same machine, edits
through a link are visible in every connected working copy immediately.

```sh
stowaway link .env       # Start with an existing ignored file
stowaway --dry-run       # Preview automatic sharing and restoration
stowaway                 # Apply both and see remaining issues
stowaway status          # See which files are shared here
```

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

See [CONTRIBUTING.md](CONTRIBUTING.md) for CLI writing and output guidelines.

## Configure

Run `stowaway config` to see the config path and available settings.
It works outside a project and never reads or changes your config.
Use `stowaway config --print-defaults` to print the original YAML template
and copy selected patterns into your config.

With no configuration, stowaway uses its built-in Git plugin and reads
`.gitignore`. Git clones with the same normalized origin share an ID. With
no origin, the common Git directory identifies linked worktrees and isolates
independent repositories. Changing origin can change which snapshots are visible.

### Automatic sharing

The first `stowaway` or `stowaway link` in a project creates
`~/.config/stowaway/stowaway.yaml` (under `$XDG_CONFIG_HOME` if set).
Existing configs stay untouched. See the [full default list](internal/project/defaults.yaml)
for environment files, local application settings, Compose overrides,
Gradle, Spring, .NET, Terraform, Helm and Claude Code. Review these rules
before sharing credentials or settings that control how tools run.
To enable just environment files in an existing config, add this block.

```yaml
auto_share:
  enabled: true
  patterns:
    - "**/.env"
    - "**/.env.local"
    - "**/.env.*.local"
```

The last rule covers files like `.env.development.local`, `.env.test.local`
and `.env.production.local`. It skips `.env.example` and `.env.production`.

With no paths, both commands save matching ignored regular files to the
selected store and replace them with links. This includes files containing
secrets. A stored version at the same path prevents automatic import, even
if the contents match. External links are never imported automatically.
Patterns start at the project root and only the current subtree is searched.
Write a leading dot explicitly for each hidden component. Recursive patterns
can take time in large trees.

Use `--no-auto-share` to skip discovery once or set `enabled: false` to
keep the patterns disabled. An explicit path or glob limits `link` to that
selection. Preview with `stowaway --dry-run` before making any changes.
Previews, help, status and the Bash hook never create this config.
After `unlink --keep --forget`, a matching local copy can be shared again
on the next run because its stored version is gone.

### Project plugins

To enable Arc, install the shipped plugin from the stowaway source directory:

```sh
config_dir="${XDG_CONFIG_HOME:-$HOME/.config}/stowaway"
mkdir -p "$config_dir/plugins"
cp plugins/arc.yaml plugins/arc-resolve "$config_dir/plugins/"
```

Add the following to `$config_dir/stowaway.yaml`:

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
hook:
  marker: .arc
  watch: .arc/HEAD
```

A resolver runs in the current directory and receives its absolute path as the
last argument. A relative executable such as `./arc-resolve` is resolved from
the plugin YAML directory. On success, print a JSON object with a stable project
`id` and absolute `root` and exit 0. Exit 1 declines the directory so the next
plugin can try it. Other exit codes, an invalid result or a launch failure stop
the command. The first matching plugin supplies both identity and ignore rules.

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
From the parent, `status` shows their targets. Enter a subtree before linking its files.
Ambiguous store selection fails before changing links.

## Commands

File commands group paths by outcome. A batch that changes some files and encounters
a conflict reports both. Paths in each group are relative to the directory where
you ran the command. Use `stowaway status <file>` for one file’s details and
`stowaway <command> --help` for its syntax.

| Command | Effect |
| --- | --- |
| `stowaway` | Run the default link operation and show remaining issues. |
| `link` | Restore missing links and auto-share new matching files under this directory. |
| `link <file-or-glob>...` | Save an ignored file and link it, restore a missing file or reconnect identical contents. |
| `unlink [file...]` | Remove managed links here. With no paths, unlink all connected files under the current directory. |
| `unlink --keep [file...]` | Replace each link with an independent file. |
| `unlink --forget <file...>` | Delete the selected shared files from storage. Combine with `--keep` to retain local copies. |
| `status [file...]` | Inspect linked, local, missing and broken files, project identity and storage. |
| `diff [file...]` | Compare shared and local versions using system `diff`. Output may contain secrets. |

### Choose a version

After `stowaway unlink --keep .env`, changes stay here. Run `stowaway link .env`
to reconnect. When the versions differ, inspect the changes before choosing.

```sh
stowaway diff .env
stowaway link .env --use-local     # Replace the shared file in every linked copy
stowaway link .env --use-shared    # Discard local edits here instead
```

Omit paths to apply either direction to all ignored files already in the
selected store under this directory. Both modes restore missing links.
Both modes also honor `auto_share` unless you pass `--no-auto-share`.
Preview the scope before replacing files.

```sh
stowaway link --use-shared --dry-run
stowaway link --use-local --dry-run
stowaway link --use-shared 'services/*/.env' --dry-run
```

For a symlink to an external
regular file, `--use-local` imports the target contents and `--use-shared`
redirects the link to an existing shared file. Both leave the external target
intact. `stowaway diff` follows external links to regular files, so its output
may include secrets from outside the project. Add `--dry-run` to link or unlink to preview effects without writing.

For example, `stowaway link 'services/*/.env.local' .env` selects matching
local files and an explicit path. Overlapping inputs count once. Use `*`, `?`
or bracket classes within a component and `**` to search across directories.
Match leading dots explicitly. Glob expansion skips directory symlinks.
With `--use-shared`, a pattern also finds stored files missing locally.
`status` and `diff` match quoted patterns against known paths.
Each link pattern must match. Explicit selections are checked for conflicts and
ignore rules before linking. Enter a directory to restore its missing links.

### Forget and clean up

`stowaway unlink .env` leaves the shared version available for a later `link`.
`stowaway unlink .env --forget` deletes it immediately, possibly removing the
last copy. Preview with `stowaway unlink .env --keep --forget --dry-run`.
Forgetting requires explicit files and can address a stored file even when
its local link is absent. Ordinary local files are preserved.

Other working copies can have broken links until you visit them. Creating
the shared file again at the same path reconnects surviving links. Writing
through a broken link can also recreate the shared file.

Run `stowaway link` to see broken links and restore missing files. Repeat
with `--prune` to remove confirmed broken links as well. Limit cleanup to
one path with `stowaway link .env --prune`. Stowaway checks the store, project,
relative path and target before cleanup. Forget leaves parent directories
in storage so only corresponding working directories need inspection. If a
storage directory disappears, restore access before cleaning up links.

### Interruptions and recovery

Glob discovery runs before taking the writer lock. Pressing Ctrl+C during
discovery or validation leaves the selected files untouched. During a batch
write, SIGINT or SIGTERM finishes the current file, prints the completed paths
and stops. Repeat the command to continue. Exit codes are 130 for SIGINT and
143 for SIGTERM.

Concurrent writers use a nonblocking OS lock on the persistent regular file
`.stowaway/writer.lock` in the storage directory. The kernel releases the lock
when the process exits, including after SIGKILL. Leave that file in place.

A forced kill cannot print a summary or finish cleanup. The CLI stages a
complete entry before replacing an existing file or link via atomic exchange.
If the filesystem refuses exchange, the command reports the error and keeps
the working entry. A private staging directory can remain after a forced kill.

After interruption, inspect `status` and repeat the original operation for
unfinished paths. An interrupted storage switch attempts rollback on
SIGINT or SIGTERM. After a forced kill, use `storage switch <name> --force`
to finish redirecting mixed links. Check the target store first.
Never use `link --use-local` to repair an unknown local file automatically.
It overwrites the shared snapshot. When another program changes a path
during replacement and rollback cannot safely complete, the error identifies
the retained entry. Preserve it until you have compared the versions.

### Named stores

`link`, `unlink` and `diff` take a single optional
`-s <store>` or `--storage <store>`. For example, `stowaway link -s dev`
connects a fresh copy. A store is inferred from connected links; a copy with
none uses the default. To redirect links in a subtree containing multiple stores, use an explicit forced switch.

```sh
stowaway storage             # List stores and the default
stowaway storage list        # Same listing
stowaway storage create dev
stowaway storage clone dev experiment
stowaway storage rename experiment sandbox
stowaway storage set-default dev
stowaway storage switch sandbox
stowaway storage switch dev --force
```

Switch only redirects existing managed links. Run `stowaway link` explicitly to restore
additional files. Rename preserves existing link targets. Only the initial `default` store and
stores registered in `.stowaway/state.json` are available. Create stores with
`storage create` or `storage clone`. The default data
directory is `$XDG_DATA_HOME/stowaway` or `~/.local/share/stowaway`.
`status` gives the physical path to a named store. Project IDs occupy one
encoded path component. Keep the data directory outside your working copies.

Use `stowaway shell-hook --on` or `stowaway shell-hook --off` to manage the hook in `~/.bashrc`.
The optional [Bash hook](shell/README.md) suggests how to restore missing shared
files on the first prompt, on directory changes and after detected branch
switches. Run `stowaway shell-hook --on` again after updating the binary.
