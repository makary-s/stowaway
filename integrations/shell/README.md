# Missing file reminders in Bash

Run `stowaway integrations install bash` to install or refresh the managed block in
`~/.bashrc`. The block runs first so line editors such as ble.sh can capture
the hook before drawing the first prompt. Later startup code should preserve
`PROMPT_COMMAND`. Open a new interactive Bash session. A login shell needs a Bash
profile that sources this file. Run `stowaway integrations` to check installation
and `stowaway integrations remove bash` to remove the block. Manage any separate manual
`source` lines yourself.

On the first prompt, after changing directory and after a detected branch
change, Stowaway checks the directory you're in and its descendants. Entering
a new worktree triggers a check. Creating one elsewhere does not.

```text
WARN [stowaway] 1 missing file · stowaway status --type missing
```

Warnings go to stderr. With ble.sh they appear before the prompt theme runs.
Set `NO_COLOR=1` to disable color. Reminders cover missing, ignored files and folders
in the applicable store. Stowaway skips tracked paths, protected metadata
and paths whose tracking status it cannot verify.
Working files, external links and broken links stay quiet. For a full diagnosis
run `stowaway status`. No files are restored automatically. Errors during a
prompt check are silent and leave the previous command's exit code intact.

A session remembers paths it already showed. Descending into a directory
with the same missing files does not repeat the reminder. A freshly observed
restoration rearms the path. Restoring and deleting it between two checks
can go unnoticed. A different worktree or branch starts a fresh set.

## Plugin support

Each prompt compares the directory and a short local signal using Bash
builtins. No background service, native VCS hooks or mise integration is
required. Stowaway runs only on an event. Checks in the same working copy
reuse the project identity while reading the current store inventory.

Git resolves its own HEAD path for each worktree. [Custom plugins](../../docs/plugins.md)
may add this optional section alongside `resolver` and `ignore`.

```yaml
hook:
  marker: .workspace
  watch: .workspace/branch
```

The marker must exist at every working root handled by the plugin. Only
declare it if that root and marker identify a stable project. The nearest
marker is checked on directory changes. Without a marker the resolver runs
normally. The watch path is relative to the resolved root. Use a short,
non-sensitive, regular text file whose first line changes with the branch.
Bash compares up to 512 bytes at the next prompt, including after switches
in an editor. A detached HEAD can also change when committing. Without a
watch path, startup and directory changes still work.
