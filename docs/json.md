# Using Stowaway from an editor or script

Run the CLI in the working directory you want to inspect. Read one JSON
object from stdout, including on nonzero exits. Check `schemaVersion` (currently
`1`), then check `error` and individual file results. Treat a missing or
unrecognized response as a failed operation and refresh before retrying.

## Inspect

In Git, inspection can save a [local repository ID](plugins.md#project-detection)
and record an `origin` association. If two projects need to merge, inspection
reports an error instead of returning a partial inventory.

```sh
stowaway status --json
stowaway status --issues --type missing --json
stowaway status --json --literal -- 'services/api/.env'
```

The response contains `project` (id, absolute root and scope), `stores`,
`store` (empty for a mixed scope), and `files`. Each shared directory appears
once. Use `kind` (`file` or `directory`) to distinguish objects and `type`
for their state, such as `linked` or `missing`. Each entry includes its path
relative to the invocation directory, ignore and storage flags,
`needsAttention` and available `actions`. An entry can include its own `store`,
a symlink `target` and an inspection `error`. Use the file's store with
`-s` for subsequent operations. Do not infer the on-disk layout from project IDs.

A broken managed link can have `"kind": "unknown"` when the last type was
unavailable during conversion. Only an exact path can prune such a link.
If the forgotten-path history is unreadable, status can still list active
entries. It returns a top-level `error` and exits with a nonzero code.
Restore the history from backup before changing shared data.

When version control tracks a path or a file inside a directory, `trackedBy`
identifies the version control system (for example, `"Git"`). A path can have
both `"ignored": true` and `"trackedBy": "Git"` if an ignore rule was added
later. A link added to version control after sharing keeps `"type": "linked"`
and reports `trackedBy`. You can still detach it. A failed check is reported
in `error`. Use `actions` to decide what to offer.

Treat actions as hints. Skip unknown actions and let the CLI verify each write.
The `link` action maps to `stowaway <path>`, `unlink` to `stowaway drop <path>`
and `unlinkKeep` to `stowaway drop <path> --keep`.
Use `--literal` to suppress glob and directory expansion in `status` and
`diff`, and glob expansion when sharing files. Place `--` before paths to
protect names that could look like commands or flags.
`drop` and `show` already take literal paths. To locate the personal configuration
without opening a project, use `stowaway config --path` (plain text).

## Change files

`stowaway --json` restores missing links. `stowaway init --json` also
shares new matches from your configured patterns. Use `--dry-run` to
preview either operation. To restore only selected paths, use `--restore-only`.

By default, `init --json` and non-interactive runs only process files.
Add `--yes` to install eligible plugin worktree hooks, including user-wide
hooks. Previous decisions still apply. Bash and VS Code are skipped.
`--dry-run` always prevents writes, including installations, answers and
project metadata. A preview with `"projectMerge": true` indicates a pending
[project merge](storage.md#merging-git-projects) across all stores.

```sh
stowaway init --yes --json --dry-run
stowaway init --yes --json
```

The same JSON object includes an optional `integrations` array. Each entry
has a `name`, a `result` (`planned`, `installed` or `failed`) and an `error`
on failure. A failed integration can coexist with successful file changes.
Check both arrays when the command exits with status 1.

```sh
stowaway --json --restore-only -- .env services/api/.env
stowaway --json --literal --expect absent -- .env.local
stowaway drop --json --keep -- .env
```

Restore only the exact paths offered to the user. `--restore-only` requires
at least one name and never adds files to the store. A local file that appeared
after inspection stays in place. For new files or directories, `--expect absent`
requires the shared version to remain absent. To import an external link after
confirmation, use `--use-local --replace-symlinks --expect TOKEN` with its
`importVersion` from status.

Each mutation reports `dryRun` and a list of `results`. Each result includes
`path`, `result` (changed, planned, unchanged or failed), and an action or error.
A planned or completed [ignore exception](files.md#one-time-ignore-exceptions)
has `"ignoreBypassed": true` on that result. The next `status` still reports
the actual `ignored` value. A visible link needs attention. A missing path
outside the rules is skipped by ordinary restore. Never infer consent to
pass `--force` from a previous result.
A failed preflight can report only the rejected paths without attempting the
rest. Explicitly linking a tracked path fails with error code `tracked`.
Automatic linking can report it as `unchanged` with action `tracked`.
A bulk restore can still complete some files. Refresh after any write.

Errors have a `code` and human-readable `message`. Examples include
`outside_project`, `invalid_arguments`, `not_ignored`, `conflict`, `path_occupied`
and `stale_version`. Handle unknown errors by displaying the message.

## Compare and replace

Only request content after an explicit user action. **These commands can
reveal secrets.** Never log their output.

```sh
stowaway show --shared -- .env
stowaway show --shared --json -- .env
```

The first command streams raw bytes. The JSON form returns base64 `content`
and, when a local file exists, its SHA-256 `localHash`, permissions as
four-digit octal strings (`localMode` and `sharedMode`, for example `"0600"`)
and an opaque `version` covering both files and their permissions.
For a local symlink, `target` is the link text used for this
comparison. It can point outside the workspace. If it differs from `target`
in the status result, including when one value is absent, refresh status
before offering a replacement.

For a separate local and shared directory, request a single comparison.

```sh
stowaway diff --json --literal -- .claude/commands
```

The response contains a text `summary` from shared to local and an opaque
`version` for both trees. An empty summary means they match. For an external
link, `target` is the link text used for this comparison. The boolean
`sharedHasSymlinks` covers all links inside the shared folder, including
unchanged and broken links. Before using
`--replace-symlinks` to redirect a link with `--use-local`, require an explicit
`false` if nested links must be preserved. Confirm the whole folder replacement
before writing.

After comparing, pass the returned token to
`stowaway --json --use-local --expect TOKEN -- .env` to update the shared
version or `stowaway --json --use-shared --expect TOKEN -- .env` to discard
local changes. Use the directory path for a tree comparison. Add
`--replace-symlinks` only after explicit consent to replace external links.
If either side changed, compare again. Never retry
without the token.
