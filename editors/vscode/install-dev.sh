#!/usr/bin/env bash
set -eu
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
command -v code >/dev/null || { echo "Add the VS Code command 'code' to PATH and retry." >&2; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go run ./editors > "$tmp/stowaway.vsix"
code --install-extension "$tmp/stowaway.vsix" --force
echo "If VS Code is open, run Developer: Reload Window."
