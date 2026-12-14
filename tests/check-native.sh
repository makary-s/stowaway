#!/usr/bin/env bash
# Run against the built native executable; all snapshots are disposable.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data"
export PATH=/bin:/usr/bin
config="$XDG_CONFIG_HOME/stowaway"
mkdir -p "$config/plugins/fixture" "$scratch/a/project/src" "$scratch/b/project/src"
cat > "$config/plugins/fixture/resolve" <<'RESOLVER'
#!/bin/sh
root=$1
while [ ! -f "$root/.localignore" ] && [ "$root" != / ]; do root=$(dirname "$root"); done
[ "$root" != / ] || exit 1
printf '{"id":"team/demo","root":"%s"}\n' "$root"
RESOLVER
chmod +x "$config/plugins/fixture/resolve"
echo 'plugins: [fixture]' > "$config/stowaway.yaml"
cat > "$config/plugins/fixture/plugin.yaml" <<'YAML'
name: fixture
resolver: ["./resolve"]
tracked: ["true"]
ignore:
  files: [".localignore"]
YAML
s() { "$binary" "$@"; }
fails() { if "$@"; then echo "unexpected success: $*" >&2; exit 1; fi; }
for root in "$scratch"/{a,b}/project; do printf '.env\n*.local\n' > "$root/.localignore"; done
cd "$scratch/a/project/src"
printf 'one\000two' > .env
cp .env "$scratch/baseline"
chmod 600 .env
s link .env
test -L .env
default_env=$(readlink .env)
cmp .env "$scratch/baseline"
cd "$scratch/b/project/src"
printf 'local only' > .env
s link
test ! -L .env
fails s link .env
test "$(cat .env)" = 'local only'
s link -s default --use-shared .env --dry-run
test "$(cat .env)" = 'local only'
test ! -L .env
s link -s default --use-shared .env
test -L .env
cmp .env "$scratch/baseline"
rm .env
printf 'external' > "$scratch/external"
ln -s ../../../external .env
fails s link .env
fails s link .env --use-shared
test "$(readlink .env)" = ../../../external
s link .env --use-shared --replace-symlinks
test "$(readlink .env)" = "$default_env"
test "$(cat "$scratch/external")" = external
printf 'changed' > .env
cmp .env "$scratch/a/project/src/.env"
s unlink --keep .env
test ! -L .env
echo 'independent' > .env
fails s link .env
s link
test "$(cat .env)" = independent
s diff .env > "$scratch/changes"
grep -F -- '-changed' "$scratch/changes"
grep -F -- '+independent' "$scratch/changes"
s link .env --use-local --dry-run
test "$(cat "$default_env")" = changed
s link .env --use-local
test "$(cat "$default_env")" = independent
s unlink .env
test ! -L .env
test ! -e .env
s link
test -L .env
s storage clone default dev
s storage rename dev playground
s storage switch playground
s status .env | grep 'Linked · playground'
test "$(readlink .env)" != "$(readlink "$scratch/a/project/src/.env")"
s storage rename playground dev
s status .env | grep 'Linked · dev'
printf second > extra.local
s link extra.local
cd "$scratch/a/project/src"
s storage switch dev
test ! -e extra.local
s link
test -L extra.local
# Deliberately mix storage targets using only our fixture links.
old_env=$(readlink "$scratch/b/project/src/.env")
active_extra=$(readlink extra.local)
s storage switch default >/dev/null 2>&1 && { echo 'missing target should block switch' >&2; exit 1; }
test "$(readlink extra.local)" = "$active_extra"
rm .env
ln -s "$default_env" .env
s status .env | grep 'Linked · default'
fails s storage switch dev
s storage switch dev --force
test "$(readlink .env)" = "$old_env"
s storage create empty
s storage set-default empty
s status .env | grep 'Linked · dev'
s unlink --keep
s status | grep 'empty (default)'
s link -s dev .env extra.local
test -L extra.local
fails s unlink --forget
s unlink extra.local --keep --forget --dry-run
test -L extra.local
test -f "$active_extra"
s unlink extra.local --keep --forget
test ! -L extra.local
test "$(cat extra.local)" = second
printf private > extra.local
test ! -e "$active_extra"
# --forget cannot visit other worktrees. Only prune this store's exact targets.
(
  cd "$scratch/b/project/src"
  test -L extra.local
  test ! -e extra.local
  ln -s /nonexistent broken.local
  ln -s "$active_extra" wrong-key.local
  s status --issues --quiet
  s status extra.local | grep 'Broken link'
  s link > "$scratch/report"
  grep -F 'link --prune' "$scratch/report"
  s link --prune --dry-run
  test -L extra.local
  s link --prune
  test ! -L extra.local
  test -L broken.local
  test -L wrong-key.local
  test -L .env
)
fails s link -s dev --storage empty
ln -s /nonexistent broken.local
fails s unlink broken.local
test -L broken.local
ln -s "$(readlink .env)" foreign.local
fails s link foreign.local
printf regular > missing.local
fails s unlink missing.local
test "$(cat missing.local)" = regular
# If a working directory is replaced by a symlink, link must leave that target alone.
mkdir edge
printf safe > edge/key.local
s link edge/key.local
mv edge edge-original
mkdir outside
ln -s outside edge
fails s link
test ! -e outside/key.local
rm edge
mv edge-original edge
s unlink --forget edge/key.local
mkdir "$scratch/c"; cp ../.localignore "$scratch/c/.localignore"; cd "$scratch/c"
s link -s dev
test -L src/.env
s status src/.env | grep 'Linked · dev'
s storage switch default
printf 'src/.env\n' > .localignore
s unlink src/.env
s link src/.env -s dev
s unlink --keep src/.env
test ! -L src/.env
cmp src/.env "$scratch/a/project/src/.env"
printf 'all native acceptance scenarios passed\n'
