#!/usr/bin/env bash
# Exercise the packaged plugins through the native binary, without network.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
plugin_dir=$(cd "$(dirname "$0")/../plugins" && pwd)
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
in_repo "$a" link token.private
in_repo "$scratch/linked" link
cmp "$a/token.private" "$scratch/linked/token.private"
in_repo "$b" link
test ! -e "$b/token.private"

git -C "$a" remote add origin https://unused:synthetic@example.test/org/project.git
git -C "$b" remote add origin git@example.test:org/project
printf remote > "$a/shared.private"
in_repo "$a" link shared.private
in_repo "$b" link
cmp "$a/shared.private" "$b/shared.private"
git -C "$b" remote set-url origin ssh://git@example.test:22/org/project.git
in_repo "$b" status shared.private | grep -q 'Linked · default'
git -C "$b" remote set-url origin git@example.test:/org/project.git
in_repo "$b" status shared.private | grep -q 'shared.private · Local'
git -C "$b" remote set-url origin git@example.test:fork/project
in_repo "$b" status shared.private | grep -q 'shared.private · Local'

mkdir "$scratch/a/local-remote"
git -C "$a" remote set-url origin ../local-remote
printf local > "$a/local.private"
in_repo "$a" link local.private
in_repo "$scratch/linked" link
cmp "$a/local.private" "$scratch/linked/local.private"
git -C "$b" remote set-url origin "file://$scratch/a/local-remote"
in_repo "$b" link
cmp "$a/local.private" "$b/local.private"

mkdir "$scratch/tools"
cat > "$scratch/tools/arc" <<'ARC'
#!/bin/sh
echo invoked >> "$MOCK_ARC_ROOT/calls"
case "$*" in
    root) printf '%s\n' "$MOCK_ARC_ROOT" ;;
    'info --json --mount') printf '{"repository":"%s"}\n' "$MOCK_ARC_REPOSITORY" ;;
    *) exit 2 ;;
esac
ARC
chmod +x "$scratch/tools/arc"
export PATH="$scratch/tools:$PATH"
mkdir -p "$(dirname "$cfg")/plugins"
cp "$plugin_dir/arc.yaml" "$plugin_dir/arc-resolve" "$(dirname "$cfg")/plugins/"
printf 'plugins: [arc]\n' > "$cfg"
for mount in first second cloudia another; do
    mkdir -p "$scratch/$mount/any/nesting"
    printf '*.private\n' > "$scratch/$mount/.arcignore"
done
export MOCK_ARC_ROOT="$scratch/first" MOCK_ARC_REPOSITORY=arcadia
printf arcadia > "$MOCK_ARC_ROOT/any/nesting/service.private"
in_repo "$MOCK_ARC_ROOT/any/nesting" link service.private
export MOCK_ARC_ROOT="$scratch/second"
# Resolver calls stop after the first prompt until the signal changes.
mkdir -p "$MOCK_ARC_ROOT/.arc"
echo first > "$MOCK_ARC_ROOT/.arc/HEAD"
(
    cd "$MOCK_ARC_ROOT"
    state=$("$binary" shell-hook --check </dev/null)
    grep -Fx '1 missing file · stowaway status --type missing' <<< "$state"
    grep -Fx "$(pwd -P)/.arc/HEAD" <<< "$state"
    cd any
    result=$("$binary" shell-hook --check <<< "${state%%$'\n'*}")
    if grep -F 'stowaway status' <<< "$result"; then exit 1; fi
    test "$(wc -l < "$MOCK_ARC_ROOT/calls")" -eq 2
)
in_repo "$MOCK_ARC_ROOT/any/nesting" link
test "$(cat "$MOCK_ARC_ROOT/any/nesting/service.private")" = arcadia
export MOCK_ARC_ROOT="$scratch/cloudia" MOCK_ARC_REPOSITORY=cloudia
in_repo "$MOCK_ARC_ROOT/any/nesting" link
test ! -e "$MOCK_ARC_ROOT/any/nesting/service.private"
printf cloudia > "$MOCK_ARC_ROOT/any/nesting/service.private"
in_repo "$MOCK_ARC_ROOT/any/nesting" link service.private
export MOCK_ARC_ROOT="$scratch/another"
in_repo "$MOCK_ARC_ROOT/any/nesting" link
test "$(cat "$MOCK_ARC_ROOT/any/nesting/service.private")" = cloudia
printf 'Git/Arc plugin checks passed\n'
