#!/usr/bin/env bash
# Run the installed prompt script with a disposable HOME and real linked worktrees.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export HOME=$scratch XDG_CONFIG_HOME=$scratch/config XDG_DATA_HOME=$scratch/data
export PATH="$scratch/bin:/usr/bin:/bin" GIT_CONFIG_NOSYSTEM=1
mkdir -p "$scratch/bin" "$scratch/a/services/app/src"
export binary
cat > "$scratch/bin/stowaway" <<'WRAPPER'
#!/bin/bash
echo check >> "$HOME/calls"
exec "$binary" "$@"
WRAPPER
chmod +x "$scratch/bin/stowaway"
cd "$scratch/a"
git init -q
printf '*.local\n' > .gitignore
git add .gitignore
git -c user.email=fixture@example.invalid -c user.name=Fixture commit -qm fixture
git worktree add -q -b second ../b
mkdir -p ../b/services/app/src
printf shared > services/app/key.local
"$binary" services/app/key.local
cat > "$HOME/rc" <<'RC'
captured_prompt=${PROMPT_COMMAND-}
# >>> stowaway shell-hook >>>
# Previously installed after the editor captured the prompt.
# <<< stowaway shell-hook <<<
RC
ln -s rc "$HOME/.bashrc"
"$binary" integrations | grep 'bash .*Update available'
"$binary" integrations install bash
"$binary" integrations install bash
test -L "$HOME/.bashrc"
"$binary" integrations | grep 'bash .*Installed'
cd ../b
cat > "$HOME/scenario" <<'SCENARIO'
set -eu
PROMPT_COMMAND=':'
source "$HOME/.bashrc"
[[ $captured_prompt == "$PROMPT_COMMAND" && $captured_prompt == *'_stowaway_prompt'* ]]
first=$PROMPT_COMMAND
source "$HOME/.bashrc"
[[ $first == "$PROMPT_COMMAND" ]]
prompt() {
    _stowaway_prompt > "$HOME/stdout" 2> "$HOME/result"
    test ! -s "$HOME/stdout"
    if [[ -n ${1-} ]]; then
        printf 'WARN [stowaway] %s · stowaway status --type missing\n' "$1" | cmp - "$HOME/result"
    else
        test ! -s "$HOME/result"
    fi
}
prompt '1 missing file'
[[ $_STOWAWAY_WATCH == */worktrees/*/HEAD ]]
code=0
(exit 7) || _stowaway_prompt || code=$?
[[ $code == 7 ]]
[[ $(wc -l < "$HOME/calls") -eq 1 ]]
builtin cd services
prompt
builtin cd app
prompt
git checkout -qb same-commit
prompt '1 missing file'
prompt
printf private > key.local
builtin cd ..
prompt
builtin cd app
rm key.local
prompt '1 missing file'
ln -s missing key.local
builtin cd ..
prompt
builtin cd app/src
prompt
# Another copy publishes a file under a previously empty subtree.
mkdir -p "$HOME/a/services/app/src"
printf another > "$HOME/a/services/app/src/new.local"
(cd "$HOME/a" && "$binary" services/app/src/new.local)
builtin cd ..
prompt '1 missing file'
builtin cd src
prompt
git init -q
builtin cd ..
prompt
builtin cd src
prompt
[[ $_STOWAWAY_WATCH == "$PWD/.git/HEAD" ]]
builtin cd ..
rm key.local
prompt '2 missing files'
git remote add origin https://example.invalid/another/project
builtin cd ..
prompt '2 missing files'
git remote remove origin
builtin cd app
prompt '2 missing files'
SCENARIO
/bin/bash --noprofile --norc -ic 'source "$HOME/scenario"'
"$binary" integrations remove bash
test "$(cat "$HOME/rc")" = 'captured_prompt=${PROMPT_COMMAND-}'
