# Configure Stowaway

Run `stowaway config` to see the config path and available settings.
It works outside a project and never reads or changes your config.
Use `stowaway config --print-defaults` to print the original YAML template
and copy selected patterns into your config.

## Automatic sharing

The first `stowaway` or `stowaway link` in a project creates
`~/.config/stowaway/stowaway.yaml` (under `$XDG_CONFIG_HOME` if set).
Existing configs stay untouched. Omitting `auto_share` disables automatic sharing. See the [full default list](../internal/project/defaults.yaml)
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
Write a leading dot explicitly for each hidden component. Wildcards skip
ignored directories. For example, `**/.claude/settings.local.json` can enter
an ignored `.claude` directory but skips copies under an ignored `node_modules/`.
Name an ignored directory explicitly in the pattern to search it. This rule
only affects new automatic shares. Existing shared files still restore normally.

Use `--no-auto-share` to skip discovery once or set `enabled: false` to
keep the patterns disabled. An explicit path or glob limits `link` to that
selection. Preview with `stowaway --dry-run` before making any changes.
Previews, help, status and the Bash hook never create this config.
After `unlink --keep --forget`, a matching local copy can be shared again
on the next run because its stored version is gone.

## Storage and project settings

Set `storage.directory` to an absolute path outside your working copies.
For example, to keep [named stores](storage.md) under your home directory,
add this to the same YAML file.

```yaml
storage:
  directory: ~/shared/stowaway
```

Changing this path switches where Stowaway looks for data. It does not move
existing files or redirect links.

By default, Stowaway uses its built-in Git plugin and reads
`.gitignore`. Git clones with the same normalized origin share an ID. With
no origin, the common Git directory identifies linked worktrees and isolates
independent repositories. Changing origin can change which snapshots are visible.

Run `stowaway plugin` to see enabled and disabled plugins. The `plugins` list
sets the lookup order for enabled external plugins. Enabling the first plugin
creates the default config if none exists.

Use [project plugins](plugins.md) to change how Stowaway
identifies projects and reads ignore rules.

[Back to Stowaway](../README.md)
