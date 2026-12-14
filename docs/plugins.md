# Project plugins and ignore rules

Git support is built in. For another version control system, supply a
resolver, a command to check tracked paths and a YAML manifest. Only install plugins
you trust. Stowaway runs them when it identifies a project.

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

## Checking tracked paths

Stowaway requires a working `tracked` command to link or restore files and
directories. Older plugins without this command can still resolve projects,
show status and remove existing links. Update the plugin before linking.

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

The directory and the symlink at the same path must both be ignored. For
example, in Git, `/settings/` ignores a directory but leaves a symlink visible.
Use `/settings` to cover both. Built-in Git checks the index automatically.
If the directory contains tracked files, share individual ignored, untracked
files instead.

## Ignore rules

For each candidate, matching starts at the repository root and continues down
to the file's parent. Each ignore file applies relative to its own directory.
Files at the same level are combined in config order. Missing names are skipped.
Directory exclusions and negations follow gitignore semantics. A rule for a
directory does not require enumerating its contents. Alternatively,
`ignore.command` runs once at the repository root and prints root-relative
rules. As with the resolver, a relative executable path such as `./rules`
is relative to the installed plugin directory. Use only one ignore source.

For built-in Git, you can configure `ignore.files` or `ignore.command` in
[stowaway.yaml](configuration.md). For external plugins, set the ignore
source in the plugin file. For example, to read two rule files, use

```yaml
ignore:
  files: [".gitignore", ".localignore"]
```

[Back to Stowaway](../README.md)
