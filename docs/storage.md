# Named stores

Use a separate store to try different settings without changing the files in
other worktrees. Run `stowaway storage` (or `stowaway storage list`) to find
the current default and the available stores.

## Try a private copy

If your links use `default`, clone that store and redirect this worktree's links.

```sh
stowaway storage clone default experiment
stowaway storage switch experiment
stowaway status
```

Cloning copies active files and whole folders across projects. The original
links stay in place. The clone starts without forgotten paths or redirects
for old links. Switching redirects existing managed links under the current
directory. Run `stowaway` to restore additional files. To switch back, run
`stowaway storage switch default`.

If another worktree combined individual files into a shared directory with
`--merge`, existing file links still share edits. `status` lists those links.
Before switching to another store, detach them with `stowaway drop --keep <path>`.
The switch stops before changing any links until you do this, even with `--force`.
The detached files stay private.

## Choose a store

Stowaway infers the store from connected links. A fresh copy uses the default.
Use `-s <store>` or `--storage <store>` with `stowaway`, `stowaway drop` or
`stowaway diff` to select one explicitly. For example, `stowaway -s dev` restores
missing links from the `dev` store without sharing new local files.
To share a file in an empty store, run `stowaway -s dev .env`.
Once connected, run `stowaway init` to share new matches in that store.

| Goal | Command |
| --- | --- |
| Create an empty store | `stowaway storage create dev` |
| Rename a store while preserving link targets | `stowaway storage rename experiment sandbox` |
| Choose a default for fresh copies | `stowaway storage set-default dev` |

## Working in a subtree

Each stored file has a project-relative path. Sibling directories can use
different stores. Check `stowaway status` in the parent, then enter the
directory you want to link. Ambiguous store selection fails before links change.
To redirect links from several stores to one, check the target first and use
`stowaway storage switch dev --force` if `dev` is the intended destination.
Here `--force` only allows mixed stores. If a link falls outside the ignore
rules, first verify the target store has the shared version. Detach the link
with `stowaway drop .settings`, switch the remaining links, then run
`stowaway -s dev --restore-only --force .settings` for that path.

## Merging Git projects

Suppose you shared files in two independent repositories, then gave both the
same `origin`. Once Stowaway has seen that address in one repository, it
can connect the other repository to the same [project](plugins.md#project-detection).
Run `stowaway --dry-run` in the other repository to preview the merge.

Commands that change files, including automatic worktree restoration, merge
compatible projects automatically. **Merging covers every store and the
entire project**, even if you run a command in a subdirectory. File selection
in the working copy still respects your current directory.

Each store keeps its own versions. Within a store, Stowaway keeps unique
paths and shares a single copy of identical files or whole directories.
Existing links continue to work in other worktrees, including ones you
haven't visited since the merge.

Different versions at the same path in one store block the merge. So do
incompatible layouts, such as a shared folder and a separately shared file
inside it. Stowaway reports the conflicting stores and paths before changing
either project. It never combines the contents of different folders. Back up
both versions, resolve the differences and preview again before retrying.

## Where files live

The default data directory is `$XDG_DATA_HOME/stowaway` or
`~/.local/share/stowaway`. Keep it outside working copies.
`stowaway status` shows the physical store path. Each project has its own
`v2/` directory in that store. Under `v2/entries/`, follow the project's
relative path, open the hidden `.stowaway/` directory and look for the
original name. Working links point directly to that file or folder.

```text
<store>/<project-id>/v2/
  entries/
    .env/
      .stowaway/
        .env
    services/
      api/
        .vscode/
          .stowaway/
            .vscode/
              settings.json
  forgotten.json
```

The object inside `.stowaway/` determines whether a path shares one file or
an entire folder. After `--merge`, each formerly independent file has a
relative symlink to its location in the merged tree. This keeps individual
links in other working copies connected.

When you [forget a path](recovery.md#forget-a-shared-file-or-directory),
Stowaway removes its entire `.stowaway/` directory and records the last
known type in `v2/forgotten.json`. This lets `status` and `--prune` find
broken links without scanning the working copy. A project with no forgotten
paths may have no history file. The history has its own format version.

```json
{
  "version": 1,
  "entries": {
    "services/api/.env": "file",
    "config": "directory",
    "local.settings": "unknown"
  }
}
```

Pruning a link in one working copy keeps the record for other copies.
Sharing that exact path again clears the record. If an interruption leaves
both a live object and a history record, the live object takes precedence.

Stowaway recognizes the initial `default` store and
stores registered in `.stowaway/state.json`. Use `storage create` or
`storage clone` to register a new store.

The project index in `.stowaway/projects.json` records Git repository IDs,
origin hashes and the aliases that keep old links working. Include the
entire data directory when you back up your shared files.

See [recovery](recovery.md) if a switch or project merge was interrupted.

## Upgrade an existing store

The CLI only reads the `v2` layout. Older stores and link targets require
a manual transition. Keep your previous CLI available until you finish.

1. Pause edits and back up the entire data directory, including hidden files.
   Use the previous CLI to check `stowaway storage` and `stowaway status` in
   each project. Record which stores and paths you use. Check your backup
   for files that are no longer linked anywhere.
2. With the previous CLI, run `stowaway drop --keep` at the root of each
   linked working copy. Check that the private copies are complete. Include
   other clones and mounts before moving the old store. Resolve any
   [broken links](recovery.md) with the previous CLI.
3. Move the old data directory aside and install the new CLI. Recreate
   named stores as needed. For each project and store, share the chosen
   versions from a working copy. For example, run `stowaway .env .vscode/`
   for the default store. Recover any unlinked files from the backup first.
4. In other copies, run `stowaway status`. Run `stowaway` to restore missing
   paths. The private copies from step 2 stay local until you explicitly
   [reconnect them](files.md#choosing-a-version). Verify each store and
   working copy before retiring the backup.

[Back to Stowaway](../README.md)
