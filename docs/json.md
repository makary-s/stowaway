# Using Stowaway from an editor or script

Run the CLI in the working directory you want to inspect. Read one JSON
object from stdout, including on nonzero exits. Check `schemaVersion` (currently
`1`), then check `error` and individual file results. Treat a missing or
unrecognized response as a failed operation and refresh before retrying.

## Inspect

```sh
stowaway status --json
stowaway status --issues --type missing --json
stowaway status --json --literal -- 'services/api/.env'
```

The response contains `project` (id, absolute root and scope), `stores`,
`store` (empty for a mixed scope), and `files`. Each file includes its path
relative to the invocation directory, type, ignore and storage flags,
`needsAttention` and available `actions`. A file can include its own `store`,
a symlink `target` and an inspection `error`. Use the file's store with
`-s` for subsequent operations. Do not infer the on-disk layout from project IDs.

Treat actions as hints. Skip unknown actions and let the CLI verify each write.
Use `--literal` to suppress glob and directory expansion in status and glob
expansion in link. Place `--` before names that could look like flags.
Unlink and show already take literal paths. To locate the personal configuration
without opening a project, use `stowaway config --path` (plain text).

## Change files

```sh
stowaway link --json --restore-only -- .env services/api/.env
stowaway link --json --literal --expect absent -- .env.local
stowaway unlink --json --keep -- .env
```

Restore only the exact paths offered to the user. `--restore-only` requires
at least one name and never adds files to the store. A local file that appeared
after inspection stays in place. For new regular files, `--expect absent`
requires the shared version to remain absent. To import an external link after
confirmation, use `--use-local --expect` with its `importVersion` from status.

Each mutation reports `dryRun` and a list of `results`. Each result includes
`path`, `result` (changed, planned, unchanged or failed), and an action or error.
A failed preflight can report only the rejected paths without attempting the
rest. A bulk restore can still complete some files. Refresh after any write.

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
and, when a local file exists, its SHA-256 `localHash` and an opaque `version`
for both sides. A local symlink can point outside the workspace.

After comparing, pass the returned token to `link --use-local --expect TOKEN -- .env`
to update the shared version or `link --use-shared --expect TOKEN -- .env` to
discard local changes. If either side changed, compare again. Never retry
without the token.
