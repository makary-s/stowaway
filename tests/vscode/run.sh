#!/usr/bin/env bash
# Use a fresh extension host and no settings from the user's editor.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME=$tmp XDG_CONFIG_HOME=$tmp/config XDG_DATA_HOME=$tmp/data
export STOWAWAY_BINARY=${STOWAWAY_BINARY:-$root/dist/stowaway}
mkdir -p "$tmp/profile/User" "$tmp/extensions" "$tmp/repo"
python3 - "$tmp/profile/User/settings.json" <<'PY'
import json, os, sys
with open(sys.argv[1], 'w') as f:
    json.dump({"stowaway.executablePath": os.path.realpath(os.environ["STOWAWAY_BINARY"]),
               "stowaway.notifications.missingFiles": False,
               "telemetry.telemetryLevel": "off", "update.mode": "none"}, f)
PY
git init -q "$tmp/repo"
touch "$tmp/repo/.stowaway-disposable"
printf '*.private\ndrop\n' > "$tmp/repo/.gitignore"
printf original > "$tmp/repo/test[1].private"
printf unrelated > "$tmp/repo/test1.private"
extension="$root/integrations/editors/vscode"
if [[ $# -eq 1 ]]; then
    unzip -q "$1" -d "$tmp/package"
    extension="$tmp/package/extension"
fi
unset VSCODE_IPC_HOOK_CLI
runner=code
if [[ -x "/Applications/Visual Studio Code.app/Contents/MacOS/Code" ]]; then
    runner="/Applications/Visual Studio Code.app/Contents/MacOS/Code"
fi
"$runner" --disable-workspace-trust --user-data-dir="$tmp/profile" --extensions-dir="$tmp/extensions" \
  --disable-extensions --skip-welcome --skip-release-notes \
  --extensionDevelopmentPath="$extension" \
  --extensionTestsPath="$root/tests/vscode/run.js" "$tmp/repo"
if [[ ! -e "$tmp/repo/.passed" ]]; then
    grep -riE 'stowaway|extension test|error' "$tmp/profile/logs" | tail -15
    exit 1
fi
cat "$tmp/repo/.passed"
