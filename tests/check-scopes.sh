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
s add -s dev one.local
cd ../crm-api
printf right > two.local
s add -s secrets two.local
cd "$scratch/two/data-ui/crm"
s sync -s dev
test -L one.local
test ! -e ../crm-api/two.local
cd ../crm-api
s sync -s secrets
test -L two.local
fails s remove ../crm/one.local -s dev
# A snapshot from dev in the secrets-connected subtree is not a missing file there.
# Model a snapshot added in a separate worktree after these links were connected.
mkdir -p "$scratch/other/data-ui/crm-api"
cp "$scratch/one/.repo" "$scratch/other/.repo"
cp "$scratch/one/.arcignore" "$scratch/other/.arcignore"
(cd "$scratch/other/data-ui/crm-api" && printf extra > unexpected.local && s add -s dev unexpected.local)
# A missing snapshot from the area's own store must still be reported.
(cd "$scratch/one/data-ui/crm-api" && printf expected > expected.local && s add expected.local)
cd ..
report=$(s status)
if grep -F 'unexpected.local' <<< "$report"; then exit 1; fi
grep -A1 -Fx 'Missing · secrets (1)' <<< "$report" | grep -Fx '  crm-api/expected.local'
grep -A2 -Fx '  Linked in:' <<< "$report" | grep -Fx '    crm-api'
grep -A2 -Fx '  Linked in:' <<< "$report" | grep -Fx '    crm'
grep -A1 -Fx 'Shared · linked to secrets (1)' <<< "$report" | grep -Fx '  crm-api/two.local'
grep -A1 -Fx 'Shared · linked to dev (1)' <<< "$report" | grep -Fx '  crm/one.local'
(cd "$scratch/other/data-ui/crm-api" && s remove unexpected.local)
(cd "$scratch/one/data-ui/crm-api" && s remove expected.local)
fails s sync
fails s sync -s dev
test "$(cat crm/one.local)" = left
test "$(cat crm-api/two.local)" = right
s detach
test ! -L crm/one.local && test ! -L crm-api/two.local
cd crm
s attach
test -L one.local && test ! -L ../crm-api/two.local
cd ..
s attach
test -L crm-api/two.local
# Mark two snapshots in the same store removed. Pruning one subtree must
# leave the other snapshot and its marker intact, including a sibling with a common prefix.
cd crm
printf disposable > old.local; s add old.local; s remove old.local; test ! -L old.local
cd ../crm-api
s storage switch dev >/dev/null 2>&1 && { echo 'unexpected switch' >&2; exit 1; }
s detach two.local
printf other > old.local; s add -s dev old.local; s remove old.local; test ! -L old.local
cd ../crm
summary=$(s prune --dry-run)
grep -Fx '  old.local' <<< "$summary"
if grep -F 'crm-api/' <<< "$summary"; then exit 1; fi
s prune --dangerous
cd ../crm-api
s sync -s dev
# No link selects dev here; retain the removed file's tombstone and snapshot.
s storage set-default dev
s prune --dry-run | grep -Fx '  old.local'
# Prepare matching snapshots in a third store so scoped and forced switching
# can both succeed without creating new working paths.
s attach two.local
s storage create combined
mkdir -p "$scratch/builder/data-ui"/{crm,crm-api}
touch "$scratch/builder/.repo"
printf '*.local\n' > "$scratch/builder/.arcignore"
cd "$scratch/builder/data-ui/crm"
printf replacement-left > one.local; s add -s combined one.local
cd ../crm-api
printf replacement-right > two.local; s add -s combined two.local
cd "$scratch/two/data-ui/crm"
s storage switch combined
test "$(cat one.local)" = replacement-left
test "$(cat ../crm-api/two.local)" = right
cd ..
fails s storage switch combined
s storage switch combined --force
test "$(cat crm-api/two.local)" = replacement-right
echo 'subtree scenarios passed'
