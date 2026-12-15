# Configure Stowaway

Run `stowaway config` to see the config path and available settings.
It works outside a project and never reads or changes your config.
Use `stowaway config --print-defaults` to print the original YAML template
and copy selected patterns into your config.

## Choose files by pattern

Run `stowaway init --dry-run` to see which ignored files and folders match
your patterns and which missing links will be restored. Run `stowaway init`
to apply the changes. Repeat it when you want to share new matches.

In another worktree, run `stowaway` to restore missing links and see remaining issues.
Use `stowaway --dry-run` to preview what will be restored.

The first time you share or restore files in a project, Stowaway creates
`~/.config/stowaway/stowaway.yaml` (under `$XDG_CONFIG_HOME` if set).
Existing configs stay untouched. The `default_links` list controls which paths
`init` selects. Omit it or set `default_links: []` to skip new matches.

See the [full default list](../internal/project/defaults.yaml)
for environment files, local application settings, Compose overrides,
Gradle, Spring, .NET, Terraform, Helm and Claude Code. Review these rules
before sharing credentials or settings that control how tools run.
To select just environment files, use this block in your config.

```yaml
default_links:
  - "**/.env"
  - "**/.env.local"
  - "**/.env.*.local"
```

The last rule covers files like `.env.development.local`, `.env.test.local`
and `.env.production.local`. It skips `.env.example` and `.env.production`.

For each new match, Stowaway saves the file or folder in the selected
store and replaces it with a link. If any store already has a shared version,
a local copy stays separate even when the contents match. To share it in
another store, select the path explicitly. External links stay untouched.

Patterns start at the project root and only the current subtree is searched.
Write a leading dot explicitly for each hidden component. Wildcards stop
at ignored directories. For example, `**/.claude/settings.local.json` can enter
an ignored `.claude` directory but skips copies under an ignored `node_modules/`.
Name an ignored directory explicitly in the pattern to search it. This rule
only affects new matches. Existing shared files still restore normally.

A trailing slash shares [whole directories](files.md#directories). New configs
include patterns like these. Add the ones you want to your `default_links` list.

```yaml
default_links:
  - "**/.claude/commands/"
  - "**/.claude/commands/*"
  - "**/.claude/commands/*/"
  - "**/.cursor/skills/"
  - "**/.cursor/skills/*/"
  - "**/.vscode/"
```

When a repository tracks some Claude commands, `commands/*` selects ignored
files directly inside the directory and `commands/*/` selects ignored
subdirectories at the same level. The defaults also use this combination for
Claude agents and hooks, Cursor commands and rules, and Windsurf rules.

If a repository tracks some Cursor skills, the second Cursor pattern picks up
individual ignored skill directories alongside them. The same pair of patterns
applies to `.claude`, `.agents`, `.codex` and `.github`.

Each match becomes one link. Files created later inside it are shared
immediately, even if they match no file pattern. An eligible parent wins
over matching children regardless of pattern order. A parent that fails the
ignore or tracked-file check leaves separately matched files eligible.
Stowaway never combines existing individual shares into a directory automatically.

To choose specific [paths or globs](files.md#paths-and-globs), pass them
instead of `init`, as in `stowaway .env`. You can combine `init` with
`--dry-run`, `--json` and [`--yes`](integrations.md#what-init-asks). To [choose a store](storage.md#choose-a-store),
restore its links first with `stowaway -s <store>`.

Previews, help, status and the Bash hook never create this config.
Stowaway remembers which integration questions you have answered in
`answered/` beside `stowaway.yaml`. These markers prevent repeated questions.
Use `stowaway integrations` to check the actual installations.

After `stowaway drop .env --keep --forget`, `stowaway init` can share a matching
local copy again if no other store has a version of that path.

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

By default, Stowaway uses its built-in Git plugin for
[project detection](plugins.md#project-detection). It reads
[global and repository ignore rules](plugins.md#ignore-rules) as well as
`.gitignore`. After upgrading, preview `stowaway init --dry-run` again.
Personal rules can make additional files eligible for sharing.

Run `stowaway plugin` to see enabled and disabled plugins. The `plugins` list
sets the lookup order for enabled external plugins. Enabling the first plugin
creates the default config if none exists.

Use [project plugins](plugins.md) to change how Stowaway
identifies projects and reads ignore rules.

[Back to Stowaway](../README.md)
