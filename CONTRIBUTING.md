# Contributing to Stowaway v2

Start with a user scenario from the [README](README.md). Describe what
changes on disk in the sending worktree, the store and each receiver.
Use synthetic secrets and disposable worktrees for development.

## Development installation

Use Go 1.26.1 or later, Git, Bash and Python 3.9+ on macOS or Linux.
From the repository root, build a standalone development binary.

```sh
./scripts/build
./dist/stowaway --version
./dist/stowaway --help
```

For a fresh local installation, follow [installation](docs/installation.md).
The development link follows subsequent builds. Use a disposable profile
if you already have another installation. A new profile still needs separate
test repositories because Git and Arc also store worktree-local state.

## Check the CLI and hooks

```sh
./scripts/test
```

The script runs the Go tests, builds the CLI and runs the shell and Python
checks matching `tests/check-*`. For a focused pass after a rebuild, use
`python3 tests/check-copy.py` or another suite in [tests](tests/).

| Suite | Scenarios |
| --- | --- |
| [Copies](tests/check-copy.py) | Real linked worktrees, private files, permissions and interrupted updates. |
| [Environment](tests/check-environment.py) | Selection, whole directories, includes and named stores. |
| [Links](tests/check-links.py) | Pause, resume, retirement, recovery and stale generations. |
| [Delivery](tests/check-delivery.py) | Receiving policies, publication outcomes and separate clones. |
| [Events](tests/check-events.py) and [hooks](tests/check-hooks.py) | Creation, entry, safe notices and preserving other handlers. |

For a changed integration, distinguish a simulated event from a live client.
The [Arc tests](internal/core/arc_test.go) use a fixture. For a real check,
use a dedicated active VFS mount, the matching [resolver](docs/plugins.md#arc-vfs)
and a private test configuration. Record the provider and CLI revisions,
mount identity checks and which operations the VFS supported.

## Check the VS Code package

With `code` on your path and a working graphical session, run

```sh
./scripts/build
bash tests/vscode/run.sh
bash tests/vscode/install.sh
```

The first editor check launches a disposable extension host. The second
packages a VSIX, installs it in an isolated profile, checks that build and
uninstalls it. `./scripts/install-vscode` targets your regular profile.

## Review a change

- Check the exact paths, stores and generations affected. Include stale
  identities, private edits and failures between replacement and recording
  the base when relevant.
- Keep publication and receiver outcomes separate in the [JSON interface](docs/json.md).
  Use count-only notices for integrations. Keep secrets out of logs.
- Update the linked scenario guide and CLI help alongside behavior changes.
  Report the platform, build revision and checks that actually ran.

The [CLI workflow](.github/workflows/release.yml) packages macOS and Linux
binaries for amd64 and arm64 plus checksums. The [editor workflow](.github/workflows/vscode.yml)
packages the VSIX separately. Publishing either artifact and migrating
existing installations are separate from local verification.
