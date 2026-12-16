# Contributing to Stowaway

A new user should be able to share an ignored file across two working copies
without opening the README. Start with what the user wants to do and what
happens to their files.

## Optional development environment

All scripts run directly from the repository root without [mise](https://mise.jdx.dev/).
If you use mise, run `mise install` to set up the development tools and
`mise tasks` to list available tasks.

Throughout this guide, you can replace `./scripts/<task>` with
`mise run <task>` and keep the same arguments.

## Development installation

From a checkout on macOS or Linux with Go 1.26.1 or later, run

```sh
./scripts/install-dev
stowaway --version
```

This builds `dist/stowaway` and points `~/.local/bin/stowaway` at it.
The expected output is `stowaway dev`. Use `./scripts/install-dev --force` to
replace an installed release or a link to another checkout.
Rebuild after editing CLI code, the embedded Bash hook or the default YAML.
For extension changes alone, run `./scripts/install-vscode`.

To build without installing, run these commands from the repository root.

```sh
./scripts/build
./dist/stowaway --version
```

## Release builds

Run `./scripts/release` on a clean `main` at the current tip of `origin/main`.
Authenticate with the GitHub CLI (`gh`). Publishing requires Git push access.
For VS Code releases, the script uses Python 3 to read the extension version.
Commit the matching manifest version before publishing.

```sh
./scripts/release cli 1.2.3
./scripts/release vscode 1.2.3
./scripts/release all 1.2.3
```

These commands preview the release. Append `--publish` to the chosen command
to push the tags and watch GitHub Actions. With `all`, both tags are pushed
atomically, but each workflow publishes independently. Let the workflows
create the releases. A manually created draft or release can block that step.
If a workflow fails after the push, inspect its run before retrying. The tags
remain on GitHub.

Pushing a stable tag such as `v1.2.3` triggers the
[release workflow](.github/workflows/release.yml). It runs the checks,
builds Darwin and Linux executables for amd64 and arm64, checks the Linux
amd64 version, then publishes the four binaries and `checksums.txt` to the
tagged GitHub release. The tag is embedded via `-X main.version`.
Keep the asset names in sync with [install.sh](install.sh).

The [VS Code workflow](.github/workflows/vscode.yml) runs separately for
`vscode-vX.Y.Z` tags. Set `version` in `integrations/editors/vscode/package.json` to the
same X.Y.Z before tagging. It publishes `stowaway.vsix` and `checksums.txt`
and leaves GitHub's Latest label for CLI releases. To build just the package,
run `go run ./integrations/editors > /tmp/stowaway.vsix`.

## Writing a command

1. **Lead with the result.** Say what changed, what stayed safe and which
   copies are affected. Put storage details after the answer.
2. **Use the user's vocabulary.** “Local only” answers whether edits are
   shared. “Regular file” only describes the filesystem entry.
3. **Reveal detail as needed.** Keep the first screen short. Show how to
   start with `.env`, restore it elsewhere and check the result. Put examples,
   scope and overwrite warnings in command help. Keep technical details in the [guides](README.md#explore-more).
4. **Give a way forward.** Explain the cause and the next safe step. If two
   versions differ, explain how to keep either one. Never suggest a blind
   retry or present `--force` as a general fix.
5. **Make suggestions runnable.** Use known names and paths relative to the
   current directory. Quote shell arguments and protect leading dashes.
   Distinguish a single file from a command that affects a whole directory.
6. **Keep the output easy to scan.** Group paths by outcome, highlight
   problems first and use one hint per group. Use consistent headings,
   indentation and markers. Color should be optional.

## Commands, examples and inline code

Put a command the user can run on its own indented line. Use bold color
in an interactive terminal. Keep prompts, punctuation and explanatory text
off that line so the command can be copied verbatim. Keep the indentation
and labels with `NO_COLOR` and in pipes.

When a value is unknown, show the syntax with a placeholder. Label sample
values explicitly, even for familiar filenames like `.env`.

```text
  To share an ignored file
    stowaway <file>

  Example
    stowaway .env
```

When the user supplied a path, show the actual command without an example.

```text
  To share this file, run
    stowaway 'my settings.env'
```

Style filenames, flags and command names mentioned in prose as inline code.
Keep shell quoting separate from styling. Use the same conventions in help,
tips, warnings and errors.

## Run the checks

Run the same checks as the CLI release workflow. This runs the Go tests,
builds the CLI and runs the Bash and Python suites on disposable data.

```sh
./scripts/test
```

## Checking the VS Code extension

With VS Code installed and the CLI built, run `bash tests/vscode/run.sh` from
the repository root. It opens a temporary extension development window and
checks linking, restoring a literal path, keeping a copy and opening a native
diff. Workspace Trust is disabled only for that disposable test profile.
Run `bash tests/vscode/install.sh` to also verify that the real `code` CLI
can install and remove the locally built VSIX in a disposable profile. This runs
the editor checks on the contents of the actual package.

## Checking the experience

Use disposable working copies and isolated config and data directories.
Start with an empty store. Run `stowaway init --dry-run` to preview matches,
share an ignored `.env` and restore it elsewhere. Run `stowaway drop .env --keep`,
edit it and try to reconnect. Can you tell which version is safe and how
to proceed? After reconnecting, try `stowaway drop .env --keep --forget`
and verify the local file survives. In the other copy, check that only
`stowaway .env --prune` removes the broken link.

Read the output at 80 columns, with color disabled and through a pipe.
Try a typo, an omitted argument and a filename with spaces and a quote.
Check that commands suggested by the CLI work as printed. Preserve stdout
for results, stderr for problems and the documented exit codes. A routine
private edit should not trigger the Bash hint. Keep the silent attention
check consistent with the visible status.
