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

## Choose a store

Stowaway infers the store from connected links. A fresh copy uses the default.
Use `-s <store>` or `--storage <store>` with `stowaway`, `stowaway drop` or
`stowaway diff` to select one explicitly. For example, `stowaway -s dev` restores
missing links from the `dev` store without sharing new local files.
To share a file in an empty store, run `stowaway -s dev .env`.
Once connected, run `stowaway --auto` to share new matches in that store.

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

## Where files live

The default data directory is `$XDG_DATA_HOME/stowaway` or
`~/.local/share/stowaway`. Keep it outside working copies.
`stowaway status` shows the physical store path. Each project ID occupies one
encoded path component. Stowaway recognizes the initial `default` store and
stores registered in `.stowaway/state.json`. Use `storage create` or
`storage clone` to register a new store.

See [recovery](recovery.md) if a switch was interrupted.

[Back to Stowaway](../README.md)
