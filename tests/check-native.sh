#!/usr/bin/env bash
# Run against the built native executable; all snapshots are disposable.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data"
export PATH=/bin:/usr/bin
config="$XDG_CONFIG_HOME/stowaway"
mkdir -p "$config/plugins" "$scratch/a/project/src" "$scratch/b/project/src"
cat > "$config/plugins/resolve" <<'RESOLVER'
#!/bin/sh
root=$1
while [ ! -f "$root/.arcignore" ] && [ "$root" != / ]; do root=$(dirname "$root"); done
[ "$root" != / ] || exit 1
printf '{"id":"team/demo","root":"%s"}\n' "$root"
RESOLVER
chmod +x "$config/plugins/resolve"
echo 'plugins: [fixture]' > "$config/stowaway.yaml"
cat > "$config/plugins/fixture.yaml" <<'YAML'
resolver: ["./resolve"]
ignore:
  files: [".arcignore"]
YAML
s() { "$binary" "$@"; }
fails() { if "$@"; then echo "unexpected success: $*" >&2; exit 1; fi; }
for root in "$scratch"/{a,b}/project; do printf '.env\n*.local\n' > "$root/.arcignore"; done
cd "$scratch/a/project/src"
printf 'one\000two' > .env
cp .env "$scratch/baseline"
chmod 600 .env
s add .env
test -L .env
default_env=$(readlink .env)
cmp .env "$scratch/baseline"
cd "$scratch/b/project/src"
printf 'local only' > .env
fails s sync
test "$(cat .env)" = 'local only'
s sync -s default --force
test -L .env
cmp .env "$scratch/baseline"
rm .env
printf 'external' > "$scratch/external"
ln -s ../../../external .env
s sync --force
test "$(readlink .env)" = "$default_env"
test "$(cat "$scratch/external")" = external
printf 'changed' > .env
cmp .env "$scratch/a/project/src/.env"
s detach .env
test ! -L .env
echo 'independent' > .env
fails s attach .env
s sync --force
test "$(cat .env)" = independent
rm .env
s sync
test ! -e .env
s attach
test -L .env
fails s apply .env
s storage clone default dev
s storage rename dev playground
s storage switch playground
s status .env | grep 'linked to playground'
test "$(readlink .env)" != "$(readlink "$scratch/a/project/src/.env")"
s storage rename playground dev
s status .env | grep 'linked to dev'
printf second > extra.local
s add extra.local
cd "$scratch/a/project/src"
s storage switch dev
test ! -e extra.local
s sync
test -L extra.local
# Deliberately mix storage targets using only our fixture links.
old_env=$(readlink "$scratch/b/project/src/.env")
active_extra=$(readlink extra.local)
s storage switch default >/dev/null 2>&1 && { echo 'missing target should block switch' >&2; exit 1; }
test "$(readlink extra.local)" = "$active_extra"
rm .env
ln -s "$default_env" .env
s status .env | grep 'linked to default'
fails s storage switch dev
s storage switch dev --force
test "$(readlink .env)" = "$old_env"
s storage create empty
s storage set-default empty
s status .env | grep 'linked to dev'
s detach
s status | grep 'empty (default)'
s attach
test -L extra.local
s remove extra.local
test ! -L extra.local
test "$(cat extra.local)" = second
printf private > extra.local
test "$(cat "$scratch/b/project/src/extra.local")" = second
# The other copy still has a live link. Pruning from there must keep it.
(cd "$scratch/b/project/src" && s prune --dangerous)
test -f "$active_extra"
s prune --dry-run | grep 'Would delete snapshots'
test -f "$(readlink "$scratch/b/project/src/extra.local")"
s prune --dangerous
test -L "$scratch/b/project/src/extra.local"
test ! -e "$scratch/b/project/src/extra.local"
fails s prune
fails s sync -s dev --storage empty
ln -s /nonexistent broken.local
fails s apply broken.local
ln -s "$(readlink .env)" foreign.local
fails s add foreign.local
printf regular > missing.local
fails s attach missing.local
# If a working directory is replaced by a symlink, sync must leave that target alone.
mkdir edge
printf safe > edge/key.local
s add edge/key.local
mv edge edge-original
mkdir outside
ln -s outside edge
fails s sync
test ! -e outside/key.local
rm edge
mv edge-original edge
s remove edge/key.local
mkdir "$scratch/c"; cp ../.arcignore "$scratch/c/.arcignore"; cd "$scratch/c"
s sync -s dev
test -L src/.env
s status | grep 'Shared · linked to dev'
s storage switch default
printf 'src/.env\n' > .arcignore
s detach src/.env
rm src/.env
s apply src/.env -s dev
test ! -L src/.env
cmp src/.env "$scratch/a/project/src/.env"
printf 'all native acceptance scenarios passed\n'
