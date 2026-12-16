# Stowaway for Visual Studio Code

Open a working copy and choose **Restore All** to reconnect missing shared
files and folders. **Show Missing** lets you review them first. Restoring
leaves existing local files and folders alone.
The extension respects ignore rules. If you shared a path with the CLI's
`--force`, update the rules or repeat the exception in the terminal to
restore it in another working copy.

Install the [Stowaway CLI](https://github.com/makary-s/stowaway/blob/main/docs/installation.md)
with support for `stowaway <path>`, `stowaway drop` and JSON schema 1
on the machine where the workspace runs. For
Remote SSH and Dev Containers, install it in that environment. If VS Code
cannot find the command, set **Stowaway: Executable Path** to its absolute
path in your user settings. Only trusted, filesystem-backed folders are supported.

## Install or update

```sh
stowaway integrations install vscode
```

With `code` on your PATH, this installs the latest stable extension from GitHub
Releases. Reload any open VS Code window after installation. To add `code` to
your PATH on macOS, run **Shell Command: Install 'code' command in PATH** in
the Command Palette and reopen the terminal.

Run `stowaway integrations` to check the installed version. To uninstall the
extension without changing shared files, run `stowaway integrations remove vscode`.

### Manual installation

If `code` is missing from your PATH, `stowaway integrations install vscode`
prints a download link. To use another compatible editor, follow these steps
directly, even if VS Code is installed.

1. Download `stowaway.vsix` from the latest stable **VS Code** release on
   [GitHub](https://github.com/makary-s/stowaway/releases).
2. In your editor's Command Palette, run **Extensions: Install from VSIX...**
   and select the downloaded file.

Use your editor's Extensions view to check or remove a manual installation.

## Daily use

- Open **Stowaway: Show Status** from the Command Palette or click the
  status bar item. Search by file name or directory.
- Right-click an ignored file or folder in Explorer and select
  **Stowaway → Manage File or Folder**. Choose **Share**.
  If version control tracks the file or anything in the folder, Stowaway
  shows which system tracks it and leaves it alone.
  A shared folder uses one link. Files you create or delete inside it
  change in every connected working copy. **Drop and Keep Local Copy**
  makes future edits independent. **Drop from Working Copy** removes the
  local link and keeps the shared version available for restoration.
- In a comparison, the shared file is read-only on the left. Save or revert
  local edits and compare again before choosing **Use Local Version** or
  **Use Shared Version** in the editor toolbar. The confirmation shows permission
  changes even when the file contents match.
  A comparison can expose secrets, including the contents of external symlinks.
- For folders, **Compare with Shared Version** opens a read-only summary.
  Choosing a version replaces the entire folder without merging. Save or revert
  unsaved changes in nested files before continuing.
- Replacing an external link requires a separate confirmation. The original
  target stays in place. If the shared folder contains symbolic links, the
  comparison stays read-only and explains why you cannot choose a version.
- **Stowaway: Refresh** checks for changes made in another program. Returning
  to the editor also refreshes the state. Each open folder has its own scope.

Explorer shows 🎟 for linked files and folders and ! for issues. Customize this with
`stowaway.fileDecorations`. Set `stowaway.statusBar` to `issues` (default),
`always` or `never`. Disable missing-file reminders with
`stowaway.notifications.missingFiles`. Project rules and stores come from
the CLI. **Stowaway: Open Configuration** opens your existing YAML file.

## Local development

From the repository root, run

```sh
./editors/vscode/install-dev.sh
```

This uses Go to package the local sources and installs the VSIX with `code`.
It works before the first release and needs no CLI rebuild or GitHub login.
To try the sources directly, run
this command from the extension directory.
`code --extensionDevelopmentPath="$PWD" /path/to/working-copy`.
The extension runs directly from JavaScript with no runtime npm dependencies.
Use UTF-8 text files for comparisons. The CLI client limits each response
to 16 MiB including base64 overhead.
