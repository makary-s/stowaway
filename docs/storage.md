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

Cloning copies the store and leaves links in place. Switching redirects existing
managed links under the current directory. Run `stowaway`
to restore additional files. To switch back, run `stowaway storage switch default`.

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
Stores live directly in the configured data directory.
`stowaway status` shows the physical store path. Each project ID occupies one
encoded path component. Each project-relative path gets its own folder under
`entries/`. Inside it, `path` holds the original path. Working links point to
`file` for an individual file or `directory/` for a whole tree.

```text
entries/
  ／.env/
    path
    file
  services／api／.vscode/
    path
    directory/
      settings.json
```

After `--merge`, each formerly independent `file` becomes a relative symlink
to its location in the shared tree. This keeps individual links in other
working copies connected.

`services/api/.vscode` becomes `services／api／.vscode`. Paths starting with a
dot get a leading `／` so Finder shows them, as in `／.claude／commands`.
A literal `／` becomes `%EF%BC%8F` and a literal `%` becomes `%25`.
Names over 255 bytes keep a readable prefix followed by `%~` and a short
hash.

Stowaway recognizes the initial `default` store and
stores registered in `.stowaway/state.json`. Use `storage create` or
`storage clone` to register a new store.

The project index in `.stowaway/projects.json` records Git repository IDs,
origin hashes and the aliases that keep old links working. Include the
entire data directory when you back up your shared files.

See [recovery](recovery.md) if a switch or project merge was interrupted.

[Back to Stowaway](../README.md)
