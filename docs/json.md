# Read CLI results in scripts

For operations on files, request one JSON document on stdout and inspect
the process exit status too. Warnings can still appear on stderr.

```sh
stowaway status --json
stowaway push .env --dry-run --json
stowaway push .env --json
```

The default command is read-only status. `status --issues` filters results.
`status -w --json` adds `worktrees` with the current worktree first, then
known peers, each with a root, receiving mode and results relative to the
queried directory or an error. Peer failures leave the local exit code
unchanged. Top-level result paths remain project-relative. `diff --stat --json`
keeps the report structure and omits file contents.

## File reports

Check `schemaVersion` before interpreting the report. A typical status
report for an unchanged copy looks like this.

```json
{
  "schemaVersion": 2,
  "dryRun": false,
  "results": [
    {"store": "default", "path": ".env", "status": "clean", "action": "skip"}
  ],
  "deliveries": []
}
```

- `results` describes the local operation per path. Treat a null list as
  empty. `status` describes the observed state before the action. To learn
  the resulting state, run `status` again.
- Link results can include the literal `target` and an `expected` destination.
  A `foreign` link points outside the store. A single explicit status query
  can include `content` (for example `identical` or `different`). A missing
  external target has `status: "broken"` and `external: true`. An `obsolete`
  store link is protected from adoption. Keep target paths private.
- `action` describes the attempted or planned operation. Check `error`
  before treating it as successful. A preview has `dryRun: true` and does
  not publish or deliver anything.
- `verified` indicates a successful comparison and synchronization record.
  `published` identifies a push that changed the shared version. An unchanged
  verified path can still reach an `auto` receiver. `strategyChanged`
  identifies a switch between copies and links. `generation` and `version`
  are opaque identifiers when present.
- `deliveries` contains separate outcomes, including receiver `root` and
  `mode` when known. A registration or discovery error can lack path details.
- A top-level `error` describes a command failure. Invalid command lines
  can exit before producing JSON. Optional fields may be absent.

Exit code `0` means the local operation succeeded. A status query can report
a conflict successfully. Code `1` indicates a per-path error and code `2`
indicates a command-level or usage error. Delivery errors alone do not fail
a push. Inspect all results before retrying a batch.

## Settings and notices

A successful `stowaway config sync --json` returns an object such as
`{"mode":"safe","source":"default"}`. See [settings](configuration.md).

Use `stowaway event notify --json` for a read-only notification. For example,

```json
{"schemaVersion":2,"modified":1,"conflicts":0,"unavailable":0}
```

The counts cover unpublished edits, conflicts or private files, and pending
or unavailable updates. Bash and agents receive counts only.

The trusted VS Code extension uses `stowaway editor notify --json` for a
read-only refresh or `editor enter --json` for an opted-in entry check.
The same counts are accompanied by a `decorations` array with the relative
`path` inside the open folder, `store` name, `strategy` (copy, link or paused)
and `status`. A managed directory has one entry. Private files without a
binding are excluded. In a multi-root window the extension passes nested
folder names after `--` to avoid counting their contents twice. Keep this report local because it contains file names.

Ordinary reports can expose paths and diagnostics. The `diff` field can
include credentials. Never forward a raw diff as a notification.

## Interactive editor requests

`status --editor --json` adds a path relative to the request directory,
available actions, live-sharing and directory flags, and an opaque token for managed items.
`diff --editor --json --literal -- PATH` requests both text snapshots, or a
directory change list. These results may contain secrets. Binary content
is omitted. When text file permissions differ, the two modes are included.

For one item, pass the token as `--expect=TOKEN` with a single
`--literal` path to add, push, pull, restore, forget or change the link.
The CLI checks the binding, identity and both versions during the operation.
If the selection has changed, refresh and review it again. Adding an
unmanaged path checks the selected store name and local snapshot.
