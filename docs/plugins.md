# Project plugins and ignore rules

Git support is built in. For another version control system, supply a
resolver, a command to check tracked paths and a YAML manifest. Only install plugins
you trust. Stowaway runs them when it identifies a project.

## Project detection

Git worktrees share files even before you set up a remote. Stowaway saves a
random repository ID in the local Git config under `stowaway.id`. All linked
worktrees share this ID. Moving a repository or copying its entire `.git`
directory preserves the ID. A fresh clone gets its own ID.

Stowaway recognizes clones of the same project by the normalized `origin`
URL. For example, `git@example.org:team/app.git` and
`https://example.org/team/app` identify the same project. Stowaway stores a
hash of the normalized address. It ignores other remotes.

After adding or changing `origin`, run `stowaway status` in the original
repository to associate the address with your project. Removing a remote
keeps your shared files available. Previous addresses still identify the
project so old clones can keep sharing files after a move.
**If an old address is reused, a new clone at that address can also access
the project's shared files.** Only restore files in copies you trust.

Older versions could give an absolute SCP address like `git@example.org:/team/app`
and a URL like `https://scp-absolute/example.org/team/app` the same hash.
After upgrading, run `stowaway status` in an existing clone of each affected
project before using a fresh clone. Stowaway uses its saved repository ID to
record the new address hash. The old hash alone cannot identify which address
it belonged to. Projects already joined remain joined.

`status`, `diff` and `show` can save the repository ID and update these
associations. They leave shared files and working copies alone. If the
repository ID and address already identify separate projects, preview
[how the projects will merge](storage.md#merging-git-projects) with
`stowaway --dry-run`. Previews and Bash reminders never record an ID or
update associations.

For other version control systems, the plugin's [resolver](#resolver-contract)
decides which working copies belong to the same project.

## Manage plugins

These commands work outside a project.

```sh
stowaway plugin                            # List plugins in lookup order
stowaway plugin add ./workspace            # Install and enable, or update
stowaway plugin add ./workspace --disabled # Alternative for a new install
stowaway plugin enable workspace
stowaway plugin disable workspace          # Keep the installed copy
stowaway plugin remove workspace           # Keep the source directory
```

Stowaway copies the directory into `plugins/<name>/` beside your user config.
Use a dedicated directory with regular files and no symlinks. Stowaway skips
`.git`. Installation checks the manifest and executables without running them.
Run `plugin add` again after editing the source. It replaces the installed copy
and preserves the plugin's position and enabled state.

Enabling appends the name to the `plugins` list in `stowaway.yaml`. Edit that
list to change priority. Built-in Git runs last unless you set
`enableBuiltinPlugins: false`.

## Example plugin

This example uses Git for tracking and a `.workspace` directory at the root
of each working copy for project identity.
The first line of `.workspace/id` identifies the project. Give copies that
should share files the same ID. The optional `.workspace/branch` file holds
the current branch name for the Bash hook.

Create a directory called `workspace` and save this as `workspace/plugin.yaml`.

```yaml
name: workspace
vcsName: Git
resolver: ["./resolve"]
tracked: ["./tracked"]
protected: [".workspace"]
ignore:
  files: [".localignore"]
hook:
  marker: .workspace
  watch: .workspace/branch
```

Save this script as `workspace/resolve`.

```python
#!/usr/bin/env python3
import json
from pathlib import Path
import sys

here = Path(sys.argv[1])
for root in (here, *here.parents):
    marker = root / ".workspace"
    if marker.is_dir():
        try:
            project = (marker / "id").read_text().splitlines()[0]
        except (OSError, IndexError) as error:
            print(error, file=sys.stderr)
            sys.exit(2)
        print(json.dumps({"id": project, "root": str(root)}))
        sys.exit(0)
sys.exit(1)
```

Save this script as `workspace/tracked`. It checks the Git index using a
literal path. This example assumes a case-sensitive working tree.

```sh
#!/bin/sh
set -eu
exec git --literal-pathspecs ls-files --cached -- "$1"
```

Make both scripts executable and install the plugin.

```sh
chmod +x workspace/resolve workspace/tracked
stowaway plugin add ./workspace
```

## Resolver contract

A resolver runs in the current directory and receives its absolute path as the
last argument. A path such as `./resolve` is relative to the plugin directory.
A bare command name uses `PATH`. On success, print a JSON object with a stable project
`id` and absolute `root` and exit 0. Exit 1 declines the directory so the next
plugin can try it. Other exit codes, an invalid result or a launch failure stop
the command. The first matching plugin supplies project identity, ignore rules
and the tracking check.

```json
{"id":"my-project","root":"/work/my-project","ignoreCase":true}
```

Set `ignoreCase` to `true` for case-insensitive ignore rules. It defaults to
`false`. This setting leaves project IDs, stored paths, command-line globs
and `default_links` patterns unchanged. The `tracked` command must handle
case matching according to the working copy's own rules.

See [Bash reminders](../shell/README.md#plugin-support) for the optional
`hook` settings.

## Worktree integration

To support automatic restore, ship an executable file named
`integrations/worktree` in your plugin. No manifest change is needed.
After `stowaway plugin add ./workspace`, the integration appears as
`workspace.worktree` in `stowaway integrations`, even outside a project.
Installing the plugin leaves automatic restore off. Enable it explicitly
only for trusted working copies, since it can expose shared secrets.

```sh
stowaway integrations install workspace.worktree
stowaway integrations remove workspace.worktree
```

Stowaway runs the executable in the installed plugin directory with two
arguments, the action and an absolute path to a Stowaway launcher. The
launcher lives outside the plugin directory and survives plugin updates.

| Action | Contract |
| --- | --- |
| `status` | Read the user registration without changing it. Exit 0 for the exact launcher, 1 if absent and installable, 2 for a conflict or failure, or 3 if installation prerequisites are missing. |
| `install` | Register the launcher for new worktrees for this user. Repeat safely and preserve other handlers. |
| `remove` | Remove only the unchanged registration. Succeed if it is already absent. |

Return 3 from `status` when a required tool is unavailable. This lets
`stowaway init` skip the question without recording a decline. When your
plugin becomes available, `init --yes` can install it without a prompt.

For install and remove, exit 0 on success and nonzero on failure. Send
diagnostics to stderr. The VCS must run the launcher synchronously from the
new root after checkout, passing the absolute root as its only argument.
Stowaway restores files only when normal project detection selects this
plugin and the same physical root. The first matching plugin wins even
when multiple plugins offer worktree hooks.

Disabling a plugin suspends restoration and status checks. Its entry stays
visible. Re-enabling resumes an installed hook. Before removing the plugin
or updating to a version without worktree support, remove the integration.
Explicit removal also works while disabled and leaves existing links intact.

## Checking tracked paths

Every plugin must declare a `tracked` command in `plugin.yaml`. Stowaway checks
that the executable is available when you install or enable the plugin.

The optional `vcsName` is the name users see in messages and in
[`trackedBy`](json.md#inspect). It defaults to `version control`.
The plugin's `name` remains its installation and configuration identifier.

Stowaway starts the command at the project root and appends the project-relative
path as a single argument. Treat the path literally, including leading dashes and
glob characters. Check the version control index even if the path is missing
or ignored locally. Exit 0 and print at least one tracked path if the path
itself or any descendant is tracked. Exit 0 with empty stdout only if none are
tracked. Send diagnostics to stderr and exit nonzero on any failure.
Stowaway leaves the path unchanged if the check fails. Never print messages
to stdout, since any output means the path is tracked.

## Protecting metadata

List the names of files or directories reserved by your plugin in `protected`.
Use literal names such as `.workspace`. Paths and glob patterns are invalid.
Stowaway always protects `.git` and `.stowaway`. It matches whole names at
any depth, regardless of case, so `.workspace-local` remains available.

Automatic discovery skips protected entries. Stowaway refuses to share or
restore a whole directory if any entry inside it is protected. If metadata
appears in a folder that is already shared, use `stowaway drop <folder>` to detach
it safely. The shared copy stays in the store.

A store clone spans projects and only applies the two built-in protections.
Each project's own rules apply when linking files from the clone.

## Sharing whole directories

By default, the directory and the symlink at the same path must both be ignored. For
example, in Git, `/settings/` ignores a directory but leaves a symlink visible.
Use `/settings` to cover both. Built-in Git checks the index automatically.
If the directory contains tracked files, share individual ignored, untracked
files instead.

## Ignore rules

By default, Git projects use these rules in order of increasing priority.

1. The file specified by Git's `core.excludesFile`, or, if unset,
   `$XDG_CONFIG_HOME/git/ignore` (usually `~/.config/git/ignore`).
2. The repository's `info/exclude`, shared across linked worktrees.
3. Each `.gitignore` from the repository root to the path's parent.

An explicit `ignore.files` or `ignore.command` in
[`stowaway.yaml`](configuration.md) replaces these defaults.

Keep local ignore files such as `.gitignore` as ordinary files. Stowaway
refuses to link them individually, even with `--force`, because it does
not follow symlinks when reading local rules.

For each candidate, matching starts at the repository root and continues down
to the file's parent. Each local ignore file applies relative to its own directory.
Files at the same level are combined in config order. Missing names are skipped.
Directory exclusions and negations follow gitignore semantics. A rule for a
directory does not require enumerating its contents. Alternatively,
`ignore.command` runs once at the repository root and prints root-relative
rules. As with the resolver, a relative executable path such as `./rules`
is relative to the installed plugin directory. Choose either files or a command.

In an external plugin's `plugin.yaml`, pair `files` with optional
`globalFiles` to read personal rules before local rules. For example,
an Arc plugin can use

```yaml
ignore:
  globalFiles: ["~/.arcignore"]
  files: [".arcignore"]
```

Use absolute paths or `~/` in `globalFiles`. Each file's rules apply relative
to the working copy root, in list order. Stowaway skips missing files and
reports read or parse errors even with `--force`. Reinstall the updated
plugin with `stowaway plugin add` followed by its source directory.

[Back to Stowaway](../README.md)
