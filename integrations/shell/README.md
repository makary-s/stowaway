# Bash notifications

Add this line to your interactive Bash startup file after your prompt setup.
Use absolute paths to a trusted checkout and binary.

```bash
source /path/to/integrations/shell/stowaway.bash /path/to/stowaway
```

The first prompt and directory changes run `event enter`. Only connected
worktrees in `auto` can receive changes on entry. An external update can leave
an editor buffer stale. Reload it before saving. Later prompts run
`event notify` to check for unpublished changes, conflicts and unavailable
updates. Identical notices stay quiet until the result or directory changes.
The hook preserves the last exit status and existing prompt commands.

Use `stowaway_disable` for this session and remove the source line for future
sessions. Run `stowaway init` to connect a worktree, `stowaway pull` to receive
changes and `stowaway status` or `stowaway doctor` to inspect problems.
`stowaway diff` can show private file contents.
