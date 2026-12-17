# One-time transition from Stowaway v1

The v2 CLI has no v1 reader. Build this offline tool separately in a trusted
checkout. It is absent from the CLI, release assets, hooks and VSIX.

```sh
./scripts/build
go test ./tools/transition/...
python3 tools/transition/rehearse.py
go build -o dist/transition ./tools/transition
```

The rehearsal uses synthetic data. It interrupts preparation before the
receipt and switching before the first binding. It tests retry, rollback,
a returning clone, private data, an alias, a directory and later v2 edits.

## Before changing anything

1. List all v1 stores and their projects, aliases, hooks, user configuration,
   installed commands and editor profiles. Record every known WT and whether
   it is accessible. For Arc use `arc wt list --json --no-status` and confirm
   the actual mount from each root. Do not mount offline worktrees just to
   migrate them. Keep this inventory private.
2. Select **one canonical v1 project** and its matching physical WT roots.
   Confirm the repository identity yourself. An old link alone cannot prove
   that a new origin should receive its data. Git requires both the clone UUID in common
   config (`stowaway.id`) and its normalized origin to match the canonical
   project in the v1 registry. For Arc, use the v1 project `arcadia`, a
   matching VFS repository and the trusted v2
   [resolver](../../integrations/arc/README.md) in the selected config home.
   Both versions must use the selected absolute XDG data home. The tool
   expects the standard v1 layout and existing writer lock.
3. Save the original CLI or link, integration files, settings and their
   permissions separately. Close editors and stop writers, including tasks,
   old shell sessions and agents. Disable the v1 shell block, Git post-checkout
   and Arc post-add handlers, VS Code extension and other v1 JSON consumers.
   Preserve unrelated handlers. Check for running writers before proceeding.
   Keep the freeze between commands. Locks exclude cooperating writers only
   during one invocation. Edits through live links bypass those locks.
4. Choose a new private backup outside the worktrees and both data roots.
   The backup contains credentials. Use a protected physical parent directory
   with enough space for a full independent copy. Use canonical absolute paths.

## Check, prepare and switch

Run from the checkout. Substitute the canonical legacy storage component,
backup path and each available WT root. Keep the same arguments on retries.

```sh
legacy=example
backup=/absolute/private/backup
first=/absolute/first
second=/absolute/second
./dist/transition scan "$legacy" "$backup" "$first" "$second"
./dist/transition prepare "$legacy" "$backup" "$first" "$second"
./dist/transition apply "$legacy" "$backup" "$first" "$second"
```

If a private symlink occupies a managed path, inspect its literal target
first. Keep that specific link untouched by supplying the same pair on each
invocation that includes its worktree. Both arguments must be absolute.
Use the exact spelling from your review. Do not derive the expected target
from a fresh read at execution time.

```sh
./dist/transition scan "$legacy" "$backup" \\
  --keep-link "$first/.env" /absolute/private/settings "$first" "$second"
```

Repeat the option for multiple exceptions. A changed target, missing path,
existing binding, transition record or literal target inside either store
stops the run. The tool compares link text without opening its destination.

Review each report before proceeding. The scan lists paths and stores, never
file contents. It does not create metadata. Preparation verifies an independent
copy of the whole v1 data home under `backup/v1`, including permissions and
literal links, then stages a fresh v2 project and records target identities.
Apply verifies those identities, records each original link before changing
it and creates local bindings. Verify the actual link targets, contents,
permissions and `stowaway status --json` in each WT using the absolute v2 CLI.
Inspect private paths separately. Keep the inventory and logs private.

| Existing data | Outcome |
| --- | --- |
| Live file or directory | One independent live v2 target per store and path, with a new generation. |
| Exact v1 link or verified alias | Points to that store's new target. Rollback restores the literal original link. |
| Historical merge redirect | Validated against its parent tree. A linked parent moves as one unit. A child link inside a private directory requires separate reconciliation. |
| Private copy, including drop with keep | Left in place without a new binding. |
| Missing file or forgotten entry | No new local file. Forgotten links are reported separately and left untouched for inspection. |
| Unknown or broken target, unverified WT or pending v1 operation | Stop and preserve all versions. Inspect before retrying. |

With the old integrations still off, move the old command aside and install
the checked v2 build in an unused path. Confirm `command -v stowaway`,
`stowaway --version` and schema 2 from `stowaway status --json`. Replace
external consumers and enable only the requested [integrations](../../docs/integrations.md).
Restart shells and reload editor windows. Check the effective CLI paths, active
hooks and VSIX version. Recheck v1 against the snapshot after a smoke test.
Do not enable automatic entry in worktrees awaiting migration.

## Recovery and completion

- Before apply, the v1 links still work. Repeat prepare after an interruption.
  Preserve incomplete staging directories until you have verified the backup.
- During apply, keep writers stopped. Repeat apply to complete a partial swap
  or run the following command on the affected roots before restoring the v1
  executable, configuration and integrations.

```sh
./dist/transition rollback "$legacy" "$backup" "$first" "$second"
```

- Rollback restores recorded links. It keeps v2 data, bindings and edits.
  Save the current v2 state separately first. Reconcile later changes explicitly
  before resuming work on v1. A paused or private file must stay private.
- A returning WT must have its original identity verified before use. Repeat
  apply with its available root and the same backup. An old link can still
  write to v1. If v1 changed, preserve both copies and reconcile manually.
  A changed generation, new object, different layout or changed strategy
  ends automatic replay. Until all WT are accounted for, defer structural
  changes or plan to reconcile those WT individually.
- Keep the original data and backups while any WT is outstanding. Finish only
  after each WT has been verified, explicitly retired or reconciled, all
  consumers use v2, no v1 writes remain and later edits are accounted for.
  Backup disposal is a separate operator decision. The tool never deletes it.
