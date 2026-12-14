# Project plugins and ignore rules

Git support is built in. For another version control system, supply an
executable resolver and a YAML file describing it. Only install plugins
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

This example uses a `.workspace` directory at the root of each working copy.
The first line of `.workspace/id` identifies the project. Give copies that
should share files the same ID. The optional `.workspace/branch` file holds
the current branch name for the Bash hook.

Create a directory called `workspace` and save this as `workspace/plugin.yaml`.

```yaml
name: workspace
resolver: ["./resolve"]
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

```sh
chmod +x workspace/resolve
stowaway plugin add ./workspace
```

## Resolver contract

A resolver runs in the current directory and receives its absolute path as the
last argument. A path such as `./resolve` is relative to the plugin directory.
A bare command name uses `PATH`. On success, print a JSON object with a stable project
`id` and absolute `root` and exit 0. Exit 1 declines the directory so the next
plugin can try it. Other exit codes, an invalid result or a launch failure stop
the command. The first matching plugin supplies both identity and ignore rules.

See [Bash reminders](../shell/README.md#plugin-support) for the optional
`hook` settings.

## Sharing whole directories

To support a directory as one shared link, add a `tracked` command to
`plugin.yaml`. For example, if the plugin has a script named `tracked`, use

```yaml
tracked: ["./tracked"]
```

Stowaway starts the command at the project root and appends the project-relative
path as a single argument. Treat the path literally, including leading dashes and
glob characters. Check the version control index even if the path is missing
or ignored locally. Exit 0 and print at least one tracked path if the path
itself or any descendant is tracked. Exit 0 with empty stdout only if none are
tracked. Send diagnostics to stderr and exit nonzero on any failure.

The directory and the symlink at the same path must both be ignored. For
example, in Git, `/settings/` ignores a directory but leaves a symlink visible.
Use `/settings` to cover both. Built-in Git checks the index automatically.
Without a working `tracked` command, external plugins can still share individual
files but cannot link a whole directory.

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
