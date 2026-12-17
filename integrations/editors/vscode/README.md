# Stowaway for VS Code

The status bar shows counts for unpublished changes, conflicts and unavailable updates in trusted workspace folders. It hides when there is nothing to report. Save a file, return to the window or run **Stowaway: Refresh** to check again. Refresh reads counts only.

1. Install the Stowaway v2 CLI. Run `stowaway init` in the folder you want to connect.
2. In VS Code user settings, set `stowaway.v2.executablePath` to the absolute path of your trusted CLI. Clear it to stop all calls. Workspace settings cannot select an executable.
3. Optionally enable `stowaway.v2.syncOnOpen` and reopen the folder. Stowaway applies the connected working copy's sync policy on entry. Only `auto` receives updates at this point, including missing items. In `safe` mode existing clean copies can receive changes during a push. In `manual` mode run `stowaway pull` yourself. Saving an older editor buffer can overwrite an external update.

Run `stowaway status` and `stowaway diff` in the relevant folder to inspect changes. Publish with `stowaway push PATH` or receive updates manually with `stowaway pull`. For unavailable updates, check the executable path and run `stowaway doctor`.
