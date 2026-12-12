#!/usr/bin/env bash
# Verify overlapping globs and full-batch validation through the native CLI.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data"
unset STOWAWAY_PROJECT_ID STOWAWAY_PROJECT_ROOT
git init -q "$scratch/repo"
cd "$scratch/repo"
printf '.env.local\n*.local\n' > .gitignore
mkdir -p group/service/{a,'two words'}
cd group
touch service/{a,'two words'}/.env.local first.local conflict.txt
if "$binary" add first.local conflict.txt; then exit 1; fi
test ! -L first.local
if "$binary" add first.local 'missing/*.local'; then exit 1; fi
test ! -L first.local
report=$("$binary" add 'service/*/.env.local' service/a/.env.local first.local)
grep -Fx 'Added: 3' <<< "$report"
for file in service/{a,'two words'}/.env.local first.local; do
    test -L "$file"
    test "$(grep -Fc -- "$file" <<< "$report")" -eq 1
done
repeat=$("$binary" add 'service/*/.env.local' first.local)
grep -Fx 'Added: 0' <<< "$repeat"
grep -Fx 'Already linked: 3' <<< "$repeat"
