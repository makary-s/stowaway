# Contributing to Stowaway

A new user should be able to share an ignored file across two working copies
without opening the README. Start with what the user wants to do and what
happens to their files.

## Writing a command

1. **Lead with the result.** Say what changed, what stayed safe and which
   copies are affected. Put storage details after the answer.
2. **Use the user's vocabulary.** “Local only” answers whether edits are
   shared. “Regular file” only describes the filesystem entry.
3. **Reveal detail as needed.** Keep the first screen short. Show how to
   start with `.env`, restore it elsewhere and check the result. Put examples,
   scope and overwrite warnings in command help. Keep internals in the README.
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
    stowaway link <file>

  Example
    stowaway link .env
```

When the user supplied a path, show the actual command without an example.

```text
  To share this file, run
    stowaway link 'my settings.env'
```

Style filenames, flags and command names mentioned in prose as inline code.
Keep shell quoting separate from styling. Use the same conventions in help,
tips, warnings and errors.

## Checking the experience

Use disposable working copies and isolated config and data directories.
Start with an empty store. Share an ignored file, restore it elsewhere,
use `unlink --keep`, edit it and try to reconnect. Can you tell which version is safe
and how to proceed? Try `unlink --keep --forget` and verify the local file survives. In the
other copy, check that only `link --prune` removes the broken link.

Read the output at 80 columns, with color disabled and through a pipe.
Try a typo, an omitted argument and a filename with spaces and a quote.
Check that commands suggested by the CLI work as printed. Preserve stdout
for results, stderr for problems and the documented exit codes. A routine
private edit should not trigger the Bash hint. Keep the silent attention
check consistent with the visible status.
