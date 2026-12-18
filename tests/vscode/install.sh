#!/usr/bin/env bash
# Package the extension, install into a private profile and run that build.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$root"
go run ./integrations/editors > "$tmp/stowaway.vsix"
unset VSCODE_IPC_HOOK_CLI
export HOME=$tmp XDG_CONFIG_HOME=$tmp/config XDG_DATA_HOME=$tmp/data XDG_CACHE_HOME=$tmp/cache
mkdir -p "$tmp/profile" "$tmp/extensions"
editor() { code --user-data-dir="$tmp/profile" --extensions-dir="$tmp/extensions" "$@"; }
editor --install-extension "$tmp/stowaway.vsix"
editor --list-extensions --show-versions | grep -i '^makary-s\.stowaway@2\.2\.0$'
bash tests/vscode/run.sh "$tmp"/extensions/makary-s.stowaway-*
editor --uninstall-extension makary-s.stowaway
test -z "$(editor --list-extensions)"
