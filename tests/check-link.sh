#!/usr/bin/env bash
# Verify overlapping globs and full-batch validation through the native CLI.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data"
git init -q "$scratch/repo"
cd "$scratch/repo"
printf '.env.local\n*.local\n' > .gitignore
mkdir -p group/service/{a,'two words'}
cd group
touch service/{a,'two words'}/.env.local first.local conflict.txt
if "$binary" link first.local conflict.txt; then exit 1; fi
test ! -L first.local
if "$binary" link first.local 'missing/*.local'; then exit 1; fi
test ! -L first.local
report=$("$binary" link 'service/*/.env.local' service/a/.env.local first.local)
grep -Fx 'Shared (3)' <<< "$report"
for file in service/{a,'two words'}/.env.local first.local; do
    test -L "$file"
    test "$(grep -Fc -- "$file" <<< "$report")" -eq 1
done
repeat=$("$binary" link 'service/*/.env.local' first.local)
test "$repeat" = 'All 3 files are already linked'
test "$("$binary" link first.local)" = '1 file is already linked'
"$binary" unlink first.local
explicit=$("$binary" link -s default --dry-run)
grep -Fx "Would link to store 'default' (1)" <<< "$explicit"
preview=$("$binary" link --dry-run)
grep -Fx 'Would link (1)' <<< "$preview"
grep -Fx 'Would change 1 · Unchanged 2 · Failed 0' <<< "$preview"
mixed=$("$binary" link)
grep -Fx 'Changed 1 · Unchanged 2 · Failed 0' <<< "$mixed"
grep -F 'first.local' <<< "$mixed"
if grep -E 'service/|Already linked' <<< "$preview$mixed"; then exit 1; fi
test "$("$binary" link)" = 'All 3 files are already linked'
"$binary" unlink --keep first.local
kept=$("$binary" link)
grep -F 'Local files kept' <<< "$kept"
grep -F 'first.local' <<< "$kept"
"$binary" storage create dev
touch second.local
report=$("$binary" link second.local)
grep -Fx "Shared in store 'default' (1)" <<< "$report"
