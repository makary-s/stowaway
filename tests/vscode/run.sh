#!/usr/bin/env bash
# Launch a disposable extension host with a connected, trusted worktree.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd -P)
tmp=$(mktemp -d)
tmp=$(cd "$tmp" && pwd -P)
trap 'rm -rf "$tmp"' EXIT
export HOME=$tmp XDG_CONFIG_HOME=$tmp/config XDG_DATA_HOME=$tmp/data XDG_CACHE_HOME=$tmp/cache
export STOWAWAY_BINARY=${STOWAWAY_BINARY:-$root/dist/stowaway}
unset VSCODE_IPC_HOOK_CLI
export GIT_CONFIG_NOSYSTEM=1
mkdir -p "$tmp/profile/User" "$tmp/extensions" "$tmp/repo/.vscode" "$tmp/peer"
for dir in "$tmp/repo" "$tmp/peer"; do
    /usr/bin/git init -q "$dir"
    /usr/bin/git -C "$dir" remote add origin https://example.org/stowaway/editor
    printf '.env\nskills\n' > "$dir/.gitignore"
done
(
    cd "$tmp/peer"
    printf original > .env
    mkdir -p group/skills
    printf example > group/skills/item
    "$STOWAWAY_BINARY" add .env group/skills
)
(
    cd "$tmp/repo"
    "$STOWAWAY_BINARY" init --sync=auto
    unlink .env
)
python3 - "$tmp" <<'PY'
import json, os, shlex, sys
from pathlib import Path
base = Path(sys.argv[1])
wrapper = base/'trusted CLI'
wrapper.write_text('#!/bin/sh\nset -eu\n' +
    ''.join(f'export {key}={shlex.quote(os.environ[key])}\n' for key in
            ('HOME', 'XDG_CONFIG_HOME', 'XDG_DATA_HOME', 'XDG_CACHE_HOME', 'PATH')) +
    'echo "$2" >> "$HOME/calls"\nexec ' + shlex.quote(os.environ['STOWAWAY_BINARY']) + ' "$@"\n')
wrapper.chmod(0o700)
foreign = base/'wrong-cli'
foreign.write_text('#!/bin/sh\ntouch ' + shlex.quote(str(base/'workspace-ran')) + '\n')
foreign.chmod(0o700)
(base/'profile/User/settings.json').write_text(json.dumps({
    'stowaway.v2.executablePath': str(wrapper), 'stowaway.v2.syncOnOpen': True,
    'telemetry.telemetryLevel': 'off', 'update.mode': 'none', 'git.enabled': False}))
(base/'editor.code-workspace').write_text(json.dumps({'folders': [{'path': 'repo'}, {'path': 'repo/group'}]}))
(base/'repo/.vscode/settings.json').write_text(json.dumps({'stowaway.v2.executablePath': str(foreign)}))
PY
extension=${1:-$root/integrations/editors/vscode}
runner=code
if [[ -x "/Applications/Visual Studio Code.app/Contents/MacOS/Code" ]]; then
    runner="/Applications/Visual Studio Code.app/Contents/MacOS/Code"
fi
launch() {
    python3 - "$runner" --disable-workspace-trust --user-data-dir="$tmp/$1" --extensions-dir="$tmp/extensions" \
        --disable-extensions --skip-welcome --skip-release-notes --disable-gpu \
        --extensionDevelopmentPath="$extension" --extensionTestsPath="$root/tests/vscode/run.js" "$tmp/editor.code-workspace" <<'PYTHON'
from pathlib import Path
import subprocess, sys, time
base = Path(sys.argv[-1]).parent
passed = base/('disabled-passed' if (base/'disabled').exists() else 'passed')
# Some macOS builds leave the isolated editor running after the test host finishes.
with (base/'editor.log').open('ab') as log:
    editor = subprocess.Popen(sys.argv[1:], stdout=log, stderr=subprocess.STDOUT)
    try:
        until = time.monotonic() + 90
        while editor.poll() is None and not passed.exists() and time.monotonic() < until:
            time.sleep(.2)
        if not passed.exists():
            raise SystemExit('VS Code extension host failed to complete its checks')
        try:
            if editor.wait(timeout=3):
                raise SystemExit('VS Code reported a test failure')
        except subprocess.TimeoutExpired:
            pass
    finally:
        if editor.poll() is None:
            editor.kill()
            editor.wait()
PYTHON
}
launch profile
cat "$tmp/passed"
touch "$tmp/disabled"
mkdir -p "$tmp/disabled-profile/User"
printf '%s' '{"telemetry.telemetryLevel":"off","git.enabled":false,"update.mode":"none"}' > "$tmp/disabled-profile/User/settings.json"
cp "$tmp/calls" "$tmp/expected"
launch disabled-profile
cmp "$tmp/calls" "$tmp/expected"
cat "$tmp/disabled-passed"
test ! -f "$tmp/workspace-ran"
test "$(grep -c '^enter$' "$tmp/calls")" = 2
if grep -rFq 'stowaway-secret-67248' "$tmp/editor.log" "$tmp/profile/logs" "$tmp/disabled-profile/logs"; then
    echo "Secret leaked into VS Code logs" >&2
    exit 1
fi
