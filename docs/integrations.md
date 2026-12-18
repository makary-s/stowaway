# Optional integrations

Use the CLI and integrations from the same v2 checkout. Install only the
handlers you need. VS Code can find the CLI automatically. Each
guide includes setup and how to stop calls.

| When | Integration | What happens |
| --- | --- | --- |
| Create a linked Git worktree | [Git post-checkout](../integrations/git/README.md) | Check creation evidence and request initial files. Cloning and switching branches do not connect a worktree. |
| Create an Arc worktree | [Arc post-add](../integrations/arc/README.md) | Confirm the new mount through the [Arc provider](plugins.md#arc-vfs). |
| Enter a directory or return to the prompt | [Bash](../integrations/shell/README.md) | Check for updates on entry and show changes in subsequent notices. |
| Open, save or refocus a trusted workspace | [VS Code](../integrations/editors/vscode/README.md) | Manage items from Explorer, compare versions and check the status bar. Receiving on open is optional. |
| Start a session or send a prompt | [Claude Code](../integrations/agents/README.md) | Report conflicts or pending updates without file contents. |

To install the local VS Code extension, run `./scripts/install-vscode` from
this checkout with `code` on your path. This replaces the extension in your
current profile. For an isolated package check, see [contributing](../CONTRIBUTING.md).
Remove it through the Extensions view.

## What can write files?

Explorer actions run explicit CLI commands on the selected item. Choosing
a version can discard edits. Review the confirmation before applying it.

Only `auto` can receive files during a creation or entry event. The creation
hooks can connect a new worktree. A directory change or editor opening
requires an existing connection. Entry checks the current subtree. It cannot
replay an earlier merge. [Receiving during push](configuration.md) is a
separate operation and works without these hooks.

Notifications use counts for unpublished edits, conflicts or private files,
and pending or unavailable updates. They do not include file contents.
Keep `diff` output private. An external update can leave your editor holding
an old version. Reload before saving.

## Shell completion

For Bash, save the script once and source it in interactive shells.

```bash
stowaway completion bash > ~/.stowaway.bash
source ~/.stowaway.bash
```

For Zsh, run `source <(stowaway completion zsh)` after `compinit`.
Completion suggests commands, flags and paths from local metadata.
It runs independently of the prompt hook.

## Work without integrations

Use `stowaway init --dry-run` and `stowaway init` to prepare a worktree,
or `stowaway pull` to receive managed files without discovering new ones.
Use `stowaway status` and `stowaway doctor` to check for problems.
Set `stowaway config sync manual` in a receiver if you also want to stop
automatic delivery on push. Live links continue to share edits.
