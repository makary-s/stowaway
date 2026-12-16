#!/usr/bin/env bash
# One repository, two independently connected directories, and a second working copy.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data"
export PATH=/bin:/usr/bin
config="$XDG_CONFIG_HOME/stowaway"
mkdir -p "$config/plugins/fixture" "$scratch"/{one,two}/apps/{shop,shop-api}
cat > "$config/plugins/fixture/resolve" <<'RESOLVER'
#!/bin/sh
root=$1
while [ ! -f "$root/.repo" ] && [ "$root" != / ]; do root=$(dirname "$root"); done
[ "$root" != / ] || exit 1
printf '{"id":"demo","root":"%s"}\n' "$root"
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
for root in "$scratch"/{one,two}; do touch "$root/.repo"; echo '*.local' > "$root/.localignore"; done
cd "$scratch/one/apps/shop"
s storage create dev
s storage create secrets
printf left > one.local
s -s dev one.local
cd ../shop-api
printf right > two.local
s -s secrets two.local
# Bulk replacement must stay under the current directory even in the same store.
(
  cd "$scratch/two/apps/shop-api"
  printf sibling > sibling.local
  s -s dev sibling.local
  s drop sibling.local
)
printf private > "$scratch/two/apps/shop-api/sibling.local"
(
  cd "$scratch/two/apps/shop"
  printf edited > one.local
  s -s dev --use-shared one.local
  test "$(cat one.local)" = left
  test ! -L ../shop-api/sibling.local
  test "$(cat ../shop-api/sibling.local)" = private
)
(cd "$scratch/two/apps/shop-api" && s drop -s dev --forget sibling.local)
rm "$scratch/two/apps/shop-api/sibling.local"
cd "$scratch/two/apps/shop"
s -s dev
test -L one.local
test ! -e ../shop-api/two.local
cd ../shop-api
s -s secrets
test -L two.local
fails s drop --forget ../shop/one.local -s dev
(
  mkdir -p nested/child
  ln -s nested/child alias
  fails s drop --forget alias/../two.local
  test -L two.local
  test "$(cat two.local)" = right
)
# A snapshot from dev in the secrets-connected subtree is not a missing file there.
# Model a snapshot added in a separate worktree after these links were connected.
mkdir -p "$scratch/other/apps/shop-api"
cp "$scratch/one/.repo" "$scratch/other/.repo"
cp "$scratch/one/.localignore" "$scratch/other/.localignore"
(cd "$scratch/other/apps/shop-api" && printf extra > unexpected.local && s -s dev unexpected.local)
# A missing snapshot from the area's own store must still be reported.
(cd "$scratch/one/apps/shop-api" && printf expected > expected.local && s expected.local)
cd ..
report=$(s status)
if grep -F 'unexpected.local' <<< "$report"; then exit 1; fi
grep -F '✓ Linked 2   ! Missing 1' <<< "$report"
grep -F '✓ shop/one.local · dev' <<< "$report"
grep -A2 -F '── shop-api' <<< "$report" | grep -F '! expected.local · Missing · secrets'
grep -A2 -F '── shop-api' <<< "$report" | grep -F '✓ two.local · secrets'
(cd "$scratch/other/apps/shop-api" && s drop --forget unexpected.local)
(cd "$scratch/one/apps/shop-api" && s drop --forget expected.local)
fails s init
fails s -s dev
test "$(cat shop/one.local)" = left
test "$(cat shop-api/two.local)" = right
s drop --keep
test ! -L shop/one.local
test ! -L shop-api/two.local
cd shop
s -s dev one.local
test -L one.local
test ! -L ../shop-api/two.local
cd ../shop-api
s -s secrets two.local
test -L two.local
fails s storage switch dev
# Two broken links in the same store. Only prune the selected subtree,
# including when a sibling directory has the same prefix.
s drop --keep two.local
printf other > old.local
s -s dev old.local
cd ../shop
printf disposable > old.local
s old.local
(
  cd "$scratch/other/apps"
  s -s dev shop/old.local shop-api/old.local
  s drop --forget shop/old.local shop-api/old.local
)
summary=$(s --prune --dry-run)
grep -Fx '  old.local' <<< "$summary"
if grep -F 'shop-api/' <<< "$summary"; then exit 1; fi
test -L old.local
s --prune
test ! -L old.local
cd ../shop-api
test -L old.local
test ! -e old.local
# With no active link to select dev, an explicit store can limit cleanup.
s -s secrets --prune
test -L old.local
s storage set-default dev
s --prune
test ! -L old.local
# Prepare matching snapshots in a third store so scoped and forced switching
# can both succeed without creating new working paths.
s -s secrets two.local
s storage create combined
mkdir -p "$scratch/builder/apps"/{shop,shop-api}
touch "$scratch/builder/.repo"
printf '*.local\n' > "$scratch/builder/.localignore"
cd "$scratch/builder/apps/shop"
printf replacement-left > one.local; s -s combined one.local
cd ../shop-api
printf replacement-right > two.local; s -s combined two.local
cd "$scratch/two/apps/shop"
s storage switch combined
test "$(cat one.local)" = replacement-left
test "$(cat ../shop-api/two.local)" = right
cd ..
fails s storage switch combined
s storage switch combined --force
test "$(cat shop-api/two.local)" = replacement-right
# A merge elsewhere leaves individual links inside a local folder.
mkdir -p settings.local/sub
printf one > settings.local/sub/item
printf two > settings.local/other
s -s combined settings.local/sub/item settings.local/other
(
  cd "$scratch/builder/apps"
  mkdir settings.local
  s -s combined --merge settings.local
)
cd settings.local/sub
s status --json | grep -F 'item'
s drop --keep
test ! -L item
test "$(cat item)" = one
test -L ../other
echo 'subtree scenarios passed'
