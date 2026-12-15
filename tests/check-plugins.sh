#!/usr/bin/env bash
# Exercise built-in Git and an external plugin through the native binary, without network.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export PATH="/usr/bin:/bin"
mkdir -p "$XDG_CONFIG_HOME/stowaway"
cfg="$XDG_CONFIG_HOME/stowaway/stowaway.yaml"
test ! -e "$cfg"

make_git() {
    git init -q "$1"
    printf '*.private\n' > "$1/.gitignore"
    git -C "$1" add .gitignore
    git -C "$1" -c user.email=fixture@example.invalid -c user.name=Fixture -c commit.gpgsign=false commit -qm fixture
}
in_repo() { (cd "$1" && shift && "$binary" "$@"); }

a="$scratch/a/repo"
b="$scratch/b/repo"
make_git "$a"
make_git "$b"
# Invalid configuration must not silently resolve through built-in Git.
printf 'unknownPluginSetting: true\n' > "$cfg"
if in_repo "$a" status >/dev/null 2>&1; then exit 1; fi
rm "$cfg"
git -C "$a" worktree add --quiet --detach "$scratch/linked"
printf first > "$a/token.private"
in_repo "$a" token.private
in_repo "$scratch/linked" init
cmp "$a/token.private" "$scratch/linked/token.private"
in_repo "$b" init
test ! -e "$b/token.private"

git -C "$a" remote add origin https://unused:synthetic@example.test/org/project.git
git -C "$b" remote add origin git@example.test:org/project
printf remote > "$a/shared.private"
in_repo "$a" shared.private
in_repo "$b" init
cmp "$a/shared.private" "$b/shared.private"
git -C "$b" remote set-url origin ssh://git@example.test:22/org/project.git
in_repo "$b" status shared.private | grep -q 'Linked · default'
# Simulate an older address record. Neither spelling can claim this hash
# without a repository ID, even when the other spelling has not been seen yet.
python3 - "$XDG_DATA_HOME/stowaway/.stowaway/projects.json" "$(git -C "$a" config --local stowaway.id)" <<'PY'
import hashlib, json, pathlib, sys
path = pathlib.Path(sys.argv[1])
index = json.loads(path.read_text())
legacy = hashlib.sha256(b"scp-absolute/example.test/org/project").hexdigest()
index["origins"]["git%2Forigin%2F" + legacy] = index["repositories"][sys.argv[2]]
path.write_text(json.dumps(index))
PY
# Different addresses start out independent. A known clone keeps its ID
# through remote changes and records each address for subsequent clones.
fresh="$scratch/fresh"
make_git "$fresh"
git -C "$fresh" remote add origin git@example.test:/org/project.git
in_repo "$fresh" status | grep -q 'No shared files'
git -C "$b" remote set-url origin git@example.test:/org/project.git
in_repo "$b"
in_repo "$fresh"
cmp "$a/shared.private" "$fresh/shared.private"
# A hostname can literally match the old absolute SCP address prefix.
other="$scratch/other-host"
make_git "$other"
git -C "$other" remote add origin https://scp-absolute/example.test/org/project.git
in_repo "$other"
test ! -e "$other/shared.private"
git -C "$b" remote set-url origin git@example.test:fork/project
in_repo "$b" status shared.private | grep -q 'Linked · default'

mkdir "$scratch/a/local-remote"
git -C "$a" remote set-url origin ../local-remote
printf local > "$a/local.private"
in_repo "$a" local.private
in_repo "$scratch/linked" init
cmp "$a/local.private" "$scratch/linked/local.private"
git -C "$b" remote set-url origin "file://$scratch/a/local-remote"
in_repo "$b" init
cmp "$a/local.private" "$b/local.private"

# An external resolver identifies copies by a marker, independent of Git.
plugins="$scratch/source"
mkdir -p "$plugins"
cat > "$plugins/plugin.yaml" <<'YAML'
name: workspace
vcsName: Example VCS
resolver: ["./resolve-workspace"]
tracked: ["./tracked"]
ignore:
  files: [".localignore"]
hook:
  marker: .workspace
  watch: .workspace/branch
YAML
cat > "$plugins/resolve-workspace" <<'RESOLVER'
#!/usr/bin/env python3
import json
from pathlib import Path
import sys

here = Path(sys.argv[1])
for root in (here, *here.parents):
    marker = root / ".workspace"
    if marker.is_dir():
        with (marker / "calls").open("a") as log:
            print("called", file=log)
        project = (marker / "id").read_text().splitlines()[0]
        print(json.dumps({"id": project, "root": str(root)}))
        sys.exit(0)
sys.exit(1)
RESOLVER
cat > "$plugins/tracked" <<'TRACKED'
#!/bin/sh
test -f .workspace/id || exit 2
case "$1" in
    any/nesting/kept.private) echo "$1" ;;
    any/nesting/error.private) exit 2 ;;
esac
TRACKED
chmod +x "$plugins/resolve-workspace" "$plugins/tracked"
"$binary" plugin add "$plugins"
for project in alpha beta; do
    for copy in first second; do
        dir="$scratch/$project/$copy"
        mkdir -p "$dir/.workspace" "$dir/any/nesting"
        echo "$project" > "$dir/.workspace/id"
        echo main > "$dir/.workspace/branch"
        echo '*.private' > "$dir/.localignore"
    done
    first="$scratch/$project/first"
    second="$scratch/$project/second"
    file=any/nesting/service.private
    in_repo "$first" init
    test ! -e "$first/$file"
    echo "$project" > "$first/$file"
    in_repo "$first/any/nesting" service.private
    (
        cd "$second"
        state=$("$binary" shell-hook --check </dev/null)
        grep -Fx '1 missing file · stowaway status --type missing' <<< "$state"
        grep -Fx "$(pwd -P)/.workspace/branch" <<< "$state"
        cd any
        result=$("$binary" shell-hook --check <<< "${state%%$'\n'*}")
        if grep -F 'stowaway status' <<< "$result"; then exit 1; fi
        test "$(wc -l < "$second/.workspace/calls")" -eq 1
    )
    in_repo "$second/any/nesting" init
    test "$(cat "$second/$file")" = "$project"
done
# A plugin's index takes precedence over ignore rules, even in a subdirectory.
sub="$first/any/nesting"
printf indexed > "$sub/kept.private"
printf local > "$sub/error.private"
if in_repo "$sub" kept.private; then exit 1; fi
in_repo "$sub" status --json kept.private | grep -q '"trackedBy":"Example VCS"'
if in_repo "$sub" error.private; then exit 1; fi
test ! -L "$sub/kept.private"
test ! -L "$sub/error.private"

# A missing tracked command invalidates the manifest. A failed check on
# an existing link is reported by status but does not prevent detaching.
sed '/^tracked:/d' "$plugins/plugin.yaml" > "$scratch/no-tracked.yaml"
cp "$scratch/no-tracked.yaml" "$plugins/plugin.yaml"
if "$binary" plugin add "$plugins"; then exit 1; fi
echo 'tracked: ["false"]' >> "$plugins/plugin.yaml"
"$binary" plugin add "$plugins"
if in_repo "$first" status --json "$file" > "$scratch/failed.json"; then exit 1; fi
grep -q '"code":"operation_failed"' "$scratch/failed.json"
in_repo "$first" drop --keep "$file"
test ! -L "$first/$file"

# Relative ignore commands belong to the plugin, even in a different working copy.
printf 'name: workspace\nresolver: ["./resolve-workspace"]\ntracked: ["./tracked"]\nignore:\n  command: ["./rules"]\n' > "$plugins/plugin.yaml"
printf '#!/bin/sh\necho "*.custom"\n' > "$plugins/rules"
chmod +x "$plugins/rules"
"$binary" plugin add "$plugins"
echo custom > "$first/file.custom"
in_repo "$first" file.custom
test -L "$first/file.custom"
in_repo "$sub" status --json kept.private | grep -q '"trackedBy":"version control"'
printf 'Git and external plugin checks passed\n'
