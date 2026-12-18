# Stowaway for VS Code

Right-click an ignored file in Explorer and choose **Stowaway → Add**. In the other worktree, use **Stowaway: Restore Missing Items** in the Command Palette and choose the file. The two copies can now change independently.

## Work with one file or folder

Use **Stowaway: Show Status** or click the status bar to pick an item. **Manage File or Folder** checks the current selection. Explorer offers shortcuts based on the last refresh. The CLI checks that the selected path is eligible before writing.

- **Push** publishes the whole copy. A skipped or unavailable receiver can pull later. **Pull** receives incoming changes. **Restore Shared Version** discards your unpublished edits.
- **Compare with Shared Version** shows the shared file on the left and the local file on the right. **Use Local Version** replaces the shared file for everyone. **Use Shared Version** replaces your local copy. If the selection changed, compare again. Save or revert unsaved edits first.
- A managed directory is one item. Its comparison lists tree changes. Choosing a side replaces the entire directory, including deletions. For differing binary files, choose a side without a text preview or cancel.
- **Enable Live Link** switches synchronized copies to live sharing. **Pause Link** isolates this worktree for an experiment. **Resume Link** lets you compare differing versions before reconnecting. **Disable Live Link** switches everyone back to copies. Offline links can break. Pull in the affected worktree to repair them.
- **Forget** removes the shared version and keeps the local item. Other worktrees can lose their links.

## Read the badges

Explorer marks each managed file or folder. Hover over it to see the strategy, current status and store. A managed folder gets one badge on the folder itself. Its parents and contents do not inherit that badge.

| Badge | Meaning |
| --- | --- |
| 🎟↔ | Independent copy |
| 🎟🔗 | Shared link |
| 🎟Ⅱ | Paused link with a local copy |

Up-to-date copies, connected links and paused links keep the theme’s normal color. Blue means a newer shared copy is available. Yellow means you have unpublished changes. Red means a conflict or broken link. To customize these colors, use `stowaway.outdatedForeground`, `stowaway.modifiedForeground` and `stowaway.conflictForeground` in `workbench.colorCustomizations`. VS Code’s Explorer decoration settings control badge and color visibility.

The status bar counts unpublished changes, conflicts and unavailable updates. It hides when there is nothing to report. Save a file, create, rename or delete a file in Explorer, return to the window or run **Stowaway: Refresh** to check again. After using the integrated terminal, run **Stowaway: Refresh** to see changes immediately.

## Connect a trusted workspace

Install the matching Stowaway v2.2 CLI on the machine that runs the extension. In a trusted local folder, the extension uses your explicit absolute `stowaway.v2.executablePath` or searches `~/.local/bin/stowaway` and trusted absolute directories on `PATH`. It rejects candidates under open workspace roots and unsafe permissions. A broken explicit setting stops discovery. Run **Stowaway: Open Configuration** to correct it or clear it for automatic search.

Turn off `stowaway.v2.enabled` to stop all calls. An empty executable path now enables discovery. Workspace settings cannot select an executable. With `stowaway.v2.syncOnOpen` enabled, a connected worktree in `auto` mode can receive updates when opened. Reload external changes before saving an old editor buffer.

Background notifications and Explorer badges never receive file contents. Explicit comparison opens read-only snapshots in memory. Keep the comparison private, as either version may contain secrets.
