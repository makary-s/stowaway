# Choose what to share

Run commands in the directory you want to manage. Paths are relative to that
directory and selection stays inside its subtree. Reports show project-relative
paths. A command with several paths can succeed for some and fail for others.

## Start with a few files

```sh
stowaway add .env settings.local --dry-run
stowaway add .env settings.local
stowaway add '**/*.local' --dry-run
stowaway add --literal 'app[1].env'
```

Use these as separate examples. Quote globs so Stowaway sees them before
your shell expands them. `add` looks for existing local matches. Other
commands match managed paths, including missing ones. `--literal` disables
globbing. Use `--` before filenames starting with a dash.

The path must be ignored and untracked. `--force` skips the ignore check
for one invocation. It does not permit tracked files, repository metadata
or following foreign links. Review paths with `--dry-run` before writing.

## Discover a service with init

`init` receives managed paths and adds new ignored matches. It preserves
local edits, private files and pauses. The root `.worktreeinclude` extends
the built-in `.env`, `.env.local` and `.env.*.local` patterns using Git ignore
syntax. For example, to include local settings and skip a test fixture, use

```gitignore
**/*.local
!skip.local
skills/
```

A matching directory includes its entire contents. To choose only certain
descendants, match the files individually instead. The include file does
not change Git's ignore rules. Review files supplied by other tools before
running `init`. An unregistered match can become a new shared path.

```sh
cd services/api
stowaway init --dry-run
stowaway init
stowaway pull --update-only
```

The last command leaves missing paths missing. A plain `pull` also restores
missing paths. Neither form discovers new local files.

## Publish a directory

```sh
stowaway add skills
stowaway diff skills
stowaway push skills --dry-run
```

A directory counts as one path. Stowaway compares names, types, permissions,
empty directories and contents. Renaming or deleting a child changes the
shared tree on the next push. Review `-` lines in the preview for removals.
Deleting the managed root locally never publishes a deletion. Run
`stowaway pull skills` to restore it.

Two independent edits to the tree can conflict even if they touch different
children. You cannot register a directory and its descendants separately.
Nested symlinks and protected metadata block the operation.

## Share a skills directory

For edits that should be visible immediately, start from a synchronized
`skills` directory registered as above. In the first worktree, run

```sh
stowaway link on skills
```

In other worktrees, use `stowaway pull skills` if they missed the switch.
Every active link now points to the same directory. Writes through the link
are immediately visible even in `manual` mode. There is no separate published
snapshot while the link is active.

To try a change in just one worktree, run

```sh
stowaway link pause skills
stowaway status skills
```

Edit the independent folder and inspect `stowaway diff skills`. A pause
survives `init`, `push` and `pull`. If the versions agree, use
`stowaway link resume skills`. If they differ, choose **one** of these actions.

| Command | Consequence |
| --- | --- |
| `stowaway link resume skills --use-shared` | Discard the experiment and reconnect to the live directory. |
| `stowaway link resume skills --use-local` | Replace the live directory for everyone with the experiment and reconnect. |

To return the project path to independent copies, run the following from
an active linked worktree. Review known peer availability before confirming.

```sh
stowaway link off skills --dry-run
stowaway link off skills --yes
```

Unavailable peers may have [broken links](recovery.md). If a copy was
paused during the switch, `link resume` keeps its edits as a local copy.

## Stop sharing

`stowaway forget skills` removes the shared object and keeps the synchronized
local content in the current worktree. It can leave other worktrees with stale
records or broken links. Keep backups. To stop sharing a link while continuing
to publish copies, use `link off` instead. Adding a forgotten path again creates
a new identity. Old links and pauses cannot claim the new object.

Use explicit paths for `add`, `link pause` and `link resume`. For `restore`,
`forget`, `link on` and `link off`, `--all` selects the entire current subtree.
Preview broad changes first.
