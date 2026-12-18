# Stowaway for VS Code

Explorer marks each managed file or folder. Hover over it to see the strategy, current status and store. A managed folder gets one badge on the folder itself. Its parents and contents do not inherit that badge.

| Badge | Meaning |
| --- | --- |
| 🎟↔ | Independent copy |
| 🎟🔗 | Shared link |
| 🎟Ⅱ | Paused link with a local copy |

Up-to-date copies, connected links and paused links keep the theme’s normal color. Blue means a newer shared copy is available. Yellow means you have unpublished changes. Red means a conflict or broken link. To customize these colors, use `stowaway.outdatedForeground`, `stowaway.modifiedForeground` and `stowaway.conflictForeground` in `workbench.colorCustomizations`. VS Code’s Explorer decoration settings control badge and color visibility.

The status bar counts unpublished changes, conflicts and unavailable updates. It hides when there is nothing to report. Save a file, create, rename or delete a file in Explorer, return to the window or run **Stowaway: Refresh** to check again. After using the integrated terminal, run **Stowaway: Refresh** to see changes immediately.

## Connect a trusted workspace

1. Install the Stowaway v2 CLI with the `editor` command. Run `stowaway init` in the folder you want to connect.
2. In VS Code user settings, set `stowaway.v2.executablePath` to the absolute path of your trusted CLI. Clear it to stop all calls. Workspace settings cannot select an executable.
3. Optionally enable `stowaway.v2.syncOnOpen` and reopen the folder. Stowaway applies the connected working copy's sync policy on entry. Only `auto` receives updates at this point, including missing items. In `safe` mode existing clean copies can receive changes during a push. In `manual` mode run `stowaway pull` yourself. Saving an older editor buffer can overwrite an external update.

Refresh uses the read-only `stowaway editor notify --json` command. The extension receives counts and workspace-relative paths with their strategy, status and store. It does not receive file contents. A failed command or invalid report clears that folder’s badges. Only the optional sync on open uses `stowaway editor enter --json`. The extension is disabled in untrusted workspaces.

Run `stowaway status` and `stowaway diff` in the relevant folder to inspect changes. Publish with `stowaway push PATH` or receive updates manually with `stowaway pull`. For unavailable updates, check the executable path and run `stowaway doctor`.
