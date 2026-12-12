# Bash branch hint

Run `stowaway shell-hook` for the current managed status and usage.
Run `stowaway shell-hook --on` to install the hook in `~/.bashrc`.
Run `stowaway shell-hook --off` to remove its managed block. Both commands can be
repeated. Changes take effect in new interactive Bash sessions. For login
shells, your Bash profile must source `~/.bashrc`. If you previously added
a manual `source .../shell/stowaway.bash` line, manage that line separately.

The hook reads the current branch with `arc info` or `git symbolic-ref`.
At the next prompt after a branch change in the same working copy, it
checks for paths needing attention. The only hint printed is
`stowaway status`; run that command from the project to see details.
The first prompt in a working copy establishes its baseline. The hook
also detects branch switches made from another terminal or an editor.
