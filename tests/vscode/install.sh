#!/usr/bin/env bash
# Exercise the real code CLI without changing the user's extensions or settings.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export STOWAWAY_BINARY=${STOWAWAY_BINARY:-$root/dist/stowaway}
REAL_CODE=$(command -v code)
export REAL_CODE
export HOME=$tmp XDG_CONFIG_HOME=$tmp/config XDG_DATA_HOME=$tmp/data
unset VSCODE_IPC_HOOK_CLI
mkdir -p "$tmp/bin" "$tmp/profile" "$tmp/extensions"
cat > "$tmp/bin/code" <<'CODE'
#!/bin/sh
set -eu
if [ "$1" = --install-extension ]; then
    cp "$2" "$HOME/bundled.vsix"
    printf '%s' "$2" > "$HOME/package-path"
fi
exec "$REAL_CODE" --user-data-dir="$HOME/profile" --extensions-dir="$HOME/extensions" "$@"
CODE
chmod +x "$tmp/bin/code"
original_path=$PATH
export PATH="$tmp/bin:$PATH"
cd "$tmp"
"$STOWAWAY_BINARY" integrations
"$STOWAWAY_BINARY" integrations install vscode
test ! -e "$(cat package-path)"
"$STOWAWAY_BINARY" integrations install vscode
"$STOWAWAY_BINARY" integrations
code --list-extensions --show-versions | grep -i '^makary-s\.stowaway@'
"$STOWAWAY_BINARY" integrations remove vscode
"$STOWAWAY_BINARY" integrations remove vscode
test -z "$(code --list-extensions)"
test ! -e "$XDG_CONFIG_HOME/stowaway/stowaway.yaml"
cd "$root"
PATH="$original_path" bash "$root/tests/vscode/run.sh" "$tmp/bundled.vsix"
