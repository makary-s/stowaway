#!/usr/bin/env bash
# One repository, two independently connected directories, and a second working copy.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data"
export PATH=/bin:/usr/bin
config="$XDG_CONFIG_HOME/stowaway"
mkdir -p "$config/plugins" "$scratch"/{one,two}/data-ui/{crm,crm-api}
cat > "$config/plugins/resolve" <<'RESOLVER'
#!/bin/sh
root=$1
while [ ! -f "$root/.repo" ] && [ "$root" != / ]; do root=$(dirname "$root"); done
[ "$root" != / ] || exit 1
printf '{"id":"demo","root":"%s"}\n' "$root"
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
for root in "$scratch"/{one,two}; do touch "$root/.repo"; echo '*.local' > "$root/.arcignore"; done
cd "$scratch/one/data-ui/crm"
s storage create dev
s storage create secrets
printf left > one.local
s link -s dev one.local
cd ../crm-api
printf right > two.local
s link -s secrets two.local
# Bulk replacement must stay under the current directory even in the same store.
(
  cd "$scratch/two/data-ui/crm-api"
  printf sibling > sibling.local
  s link -s dev sibling.local
  s unlink sibling.local
)
printf private > "$scratch/two/data-ui/crm-api/sibling.local"
(
  cd "$scratch/two/data-ui/crm"
  printf edited > one.local
  s link -s dev --use-shared
  test "$(cat one.local)" = left
  test ! -L ../crm-api/sibling.local
  test "$(cat ../crm-api/sibling.local)" = private
)
(cd "$scratch/two/data-ui/crm-api" && s unlink -s dev --forget sibling.local)
rm "$scratch/two/data-ui/crm-api/sibling.local"
cd "$scratch/two/data-ui/crm"
s link -s dev
test -L one.local
test ! -e ../crm-api/two.local
cd ../crm-api
s link -s secrets
test -L two.local
fails s unlink --forget ../crm/one.local -s dev
# A snapshot from dev in the secrets-connected subtree is not a missing file there.
# Model a snapshot added in a separate worktree after these links were connected.
mkdir -p "$scratch/other/data-ui/crm-api"
cp "$scratch/one/.repo" "$scratch/other/.repo"
cp "$scratch/one/.arcignore" "$scratch/other/.arcignore"
(cd "$scratch/other/data-ui/crm-api" && printf extra > unexpected.local && s link -s dev unexpected.local)
# A missing snapshot from the area's own store must still be reported.
(cd "$scratch/one/data-ui/crm-api" && printf expected > expected.local && s link expected.local)
cd ..
report=$(s status)
if grep -F 'unexpected.local' <<< "$report"; then exit 1; fi
grep -F '✓ Linked 2   ! Missing 1' <<< "$report"
grep -F '✓ crm/one.local · dev' <<< "$report"
grep -A2 -F '── crm-api' <<< "$report" | grep -F '! expected.local · Missing · secrets'
grep -A2 -F '── crm-api' <<< "$report" | grep -F '✓ two.local · secrets'
(cd "$scratch/other/data-ui/crm-api" && s unlink --forget unexpected.local)
(cd "$scratch/one/data-ui/crm-api" && s unlink --forget expected.local)
fails s link
fails s link -s dev
test "$(cat crm/one.local)" = left
test "$(cat crm-api/two.local)" = right
s unlink --keep
test ! -L crm/one.local
test ! -L crm-api/two.local
cd crm
s link -s dev one.local
test -L one.local
test ! -L ../crm-api/two.local
cd ../crm-api
s link -s secrets two.local
test -L two.local
fails s storage switch dev
# Two broken links in the same store. Only prune the selected subtree,
# including when a sibling directory has the same prefix.
s unlink --keep two.local
printf other > old.local
s link -s dev old.local
cd ../crm
printf disposable > old.local
s link old.local
(
  cd "$scratch/other/data-ui"
  s link -s dev crm/old.local crm-api/old.local
  s unlink --forget crm/old.local crm-api/old.local
)
summary=$(s link --prune --dry-run)
grep -Fx '  old.local' <<< "$summary"
if grep -F 'crm-api/' <<< "$summary"; then exit 1; fi
test -L old.local
s link --prune
test ! -L old.local
cd ../crm-api
test -L old.local
test ! -e old.local
# With no active link to select dev, an explicit store can limit cleanup.
s link -s secrets --prune
test -L old.local
s storage set-default dev
s link --prune
test ! -L old.local
# Prepare matching snapshots in a third store so scoped and forced switching
# can both succeed without creating new working paths.
s link -s secrets two.local
s storage create combined
mkdir -p "$scratch/builder/data-ui"/{crm,crm-api}
touch "$scratch/builder/.repo"
printf '*.local\n' > "$scratch/builder/.arcignore"
cd "$scratch/builder/data-ui/crm"
printf replacement-left > one.local; s link -s combined one.local
cd ../crm-api
printf replacement-right > two.local; s link -s combined two.local
cd "$scratch/two/data-ui/crm"
s storage switch combined
test "$(cat one.local)" = replacement-left
test "$(cat ../crm-api/two.local)" = right
cd ..
fails s storage switch combined
s storage switch combined --force
test "$(cat crm-api/two.local)" = replacement-right
echo 'subtree scenarios passed'
