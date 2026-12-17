# Restore new Git worktrees

In a trusted repository, run the installer with an absolute path to the
trusted executable. The installer uses Python 3.9+ and `/usr/bin/git`.

```sh
/path/to/integrations/git/worktree install /path/to/stowaway
/path/to/integrations/git/worktree remove /path/to/stowaway
```

The repository's `post-checkout` hook runs the previous handler first and
preserves its exit status. Removal checks the saved handler's SHA-256 before
restoring it. If the backup changed, review both hooks before removing either. If you use
`core.hooksPath` or a symlinked hook, keep your current setup and run
`stowaway init` manually in a new worktree.

Only `git worktree add` with checkout in this repository requests initial
restoration. A clone, branch switch or ordinary directory change doesn't.
The hook checks Git's null previous HEAD, linked worktree directory and
cleared `GIT_DIR`. It passes `event create git <absolute-git-dir>` to the CLI
for a second identity check. With a different hook environment, use `stowaway pull`
in the new worktree. Only `auto` receives files on creation. Check
`stowaway config sync` and `stowaway status` in the new worktree.
