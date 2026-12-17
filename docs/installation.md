# Install Stowaway v2

Use macOS or Linux with Git and a filesystem that supports atomic exchange
and directory locks. The source build requires Bash and Go 1.26.1 or later.
Use this version only with new environments. The one-time transition from
older installations is separate. There is no v1 storage or JSON compatibility.

## Install from a trusted source checkout

```sh
./scripts/install-dev
export PATH="$HOME/.local/bin:$PATH"
command -v stowaway
stowaway --version
```

The installer builds `dist/stowaway` and links `~/.local/bin/stowaway` to it.
Expect `stowaway dev`. The installer refuses an occupied destination.
Keep the checkout in place and run `./scripts/build` to rebuild.
Only trusted users should be able to modify this checkout,
especially if hooks run the binary automatically.

## Try v2 alongside an existing installation

Build without linking the executable. Use a disposable shell and **fresh
test repositories**. Changing the XDG directories alone does not isolate
worktree metadata or repository hooks.

```sh
./scripts/build
export PATH="$PWD/dist:$PATH"
sandbox=$(mktemp -d)
export HOME="$sandbox"
export XDG_DATA_HOME="$sandbox/data"
export XDG_CONFIG_HOME="$sandbox/config"
export XDG_CACHE_HOME="$sandbox/cache"
stowaway --version
```

Use artificial data and test worktrees outside the data directory. Leave
the shell when finished. Keep the temporary directory until you have
reviewed any files you want to retain.

## Release builds

Once a v2 release is available, use `./install.sh --version v2.X.Y` with
the exact published tag in place of `v2.X.Y`. Release targets are macOS
and Linux on arm64 and amd64. For now, use the source checkout above.

## Remove the CLI

Disable each [integration](integrations.md) first. If you have active links,
decide whether to [return them to copies](files.md#share-a-skills-directory)
before uninstalling. Check the target at `~/.local/bin/stowaway`, then run

```sh
./install.sh --uninstall
```

The installer checks its receipt before removing the command.
It leaves files, stores, settings and
worktree metadata in place. Deleting a store can destroy the only copy of
a live link target. Read [storage](storage.md) before cleaning up.
