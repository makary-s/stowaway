# Restore new Arc worktrees

Install the executable `resolve` next to the generated launcher under
`${XDG_CONFIG_HOME:-$HOME/.config}/stowaway-v2/plugins/arc/`. Use Python 3 and
absolute paths to the installer and trusted CLI.

```sh
/path/to/integrations/arc/worktree install /path/to/stowaway
/path/to/integrations/arc/worktree remove /path/to/stowaway
```

The installer manages `worktree.post-add.stowaway-v2` under `[hooks]` in
`~/.arcconfig` and leaves other named handlers in place. Disable older
Stowaway hooks independently before enabling this one.

Arc passes the new worktree's absolute path to the launcher. The resolver
must confirm the same active root. The launcher passes its mount identifier
to `event create arc <mount-id>` so the CLI can verify it again. Only `auto` receives files on creation.
A remount does not invoke this handler. Run `stowaway pull` manually to
receive files and `stowaway status` to check the result.
