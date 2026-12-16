#!/usr/bin/env bash
# Compare real stowaway decisions for missing paths with Git's ignore engine.
set -eu
binary=${STOWAWAY_BINARY:-"$(cd "$(dirname "$0")/.." && pwd)/dist/stowaway"}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
repo="$scratch/repo"
export XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data"
mkdir -p "$repo/services/api/deep" "$repo/blocked" "$repo/libs/[app]/deep" "$XDG_CONFIG_HOME/stowaway"
git -C "$repo" init -q
cat > "$XDG_CONFIG_HOME/stowaway/stowaway.yaml" <<'YAML'
ignore:
  files: [".gitignore", ".localignore"]
YAML
printf '%s\n' '*.env' '/cfg[!0]x.conf' 'blocked/' 'services/*/deep/' > "$repo/.gitignore"
printf '%s\n' '*.local' '!item[[:digit:]].local' 'kind[!_[:alpha:][:digit:]]' '?.one' '??.two' 'я.case' >> "$repo/.gitignore"
printf '%s\n' '!service**/public.local' '!serv*ce**/private.local' '!service?***/more.local' >> "$repo/.gitignore"
printf '%s\n' 'foo/***/bar' 'i[[:].test' 'i[a-[:digit:]].test' >> "$repo/.gitignore"
printf '%s\n' 'data/[!/]foo' 'data\/foo' 'data/[/-a]range' 'data/[!\/]name' 'skip\/' 'nested/**\/x' 'nested\/prefix**/y' >> "$repo/.gitignore"
printf '%s\n' '!deep/' '!allow.env' '/direct' 'build/' '\!literal' '\#literal' 'skip' > "$repo/services/api/.gitignore"
printf '%s\n' '!ignored-child' > "$repo/blocked/.gitignore"
printf '%s\n' 'found.env' '!allow.env' '/direct' > "$repo/libs/[app]/.gitignore"
# Add a lower-priority source first; a later per-directory file wins.
printf '%s\n' 'allow.env' '!skip' > "$repo/services/api/.localignore"

check() {
    local cwd=$1 key=$2 expected=$3 output observed
    output=$(cd "$repo/$cwd" && "$binary" status "$key")
    case "$output" in
      *'Ignore rules: no match'*) observed=no ;;
      *'Ignore rules: matched'*) observed=yes ;;
      *) echo "Unexpected status of $cwd/$key: $output" >&2; exit 1 ;;
    esac
    if [[ $observed != "$expected" ]]; then
        echo "Expected ignored=$expected for $cwd/$key. Output: $output" >&2
        exit 1
    fi
}
git -C "$repo" config core.ignorecase false
check . services/api/probe.ENV no
printf '%s\n' '!leading[]-a].local' '!negative[!]-a].local' '!caret[^]-a].local' >> "$repo/.gitignore"
check . leading_.local no
check . negative_.local yes
check . caret_.local yes
git -C "$repo" config core.ignorecase true
check . services/api/probe.ENV yes
check . Я.case no
printf '%s\n' '!range[A-z].local' '!span[S-b].local' >> "$repo/.gitignore"
for key in range_.local span_.local spanA.local spanS.local spanM.local leading_.local negative_.local caret_.local; do
    if git -C "$repo" check-ignore --no-index -q -- "$key"; then expected=yes; else expected=no; fi
    check . "$key" "$expected"
done
git -C "$repo" config --unset core.ignorecase
check . services/api/probe.ENV no
check . services/api/allow.env yes
check services/api allow.env yes
check services/api deep/allow.env yes
check . services/api/skip no
if (cd "$repo" && "$binary" --force services/api/.localignore >/dev/null 2>&1); then
    echo 'Expected the configured local ignore file to stay private' >&2
    exit 1
fi
test ! -L "$repo/services/api/.localignore"
check . services/api/.localignore no
check . services/api/allow.env yes
rm "$repo/services/api/.localignore"
# Older Git versions strip "service" and treat the remaining **/ as recursive.
# In service**/public.local the stars match only within the directory name.
check . serviceA/public.local no
check . serviceA/c/public.local yes
check . servicepublic.local yes
for key in 'cfg/x.conf' 'cfgAx.conf' 'services/api/allow.env' 'services/api/deep/readme' 'services/api/deep/plain.env' \
        'serviceA/c/private.local' 'serviceA/private.local' \
        'serviceA/more.local' 'serviceA/c/more.local' 'foo/bar' 'foo/o/i/bar' 'i:.test' 'i9.test' 'id].test' \
        'data/foo' 'data/1foo' 'data/foo/sub' 'data/a/foo' 'data/0range' 'data/1name' 'skip/x' 'nested/x' 'nested/a/x' 'nested/prefix/a/y' \
        'item1.local' 'itemX.local' 'kindA' 'kind1' 'kind_' 'kind-' 'Я.one' 'Я.two' \
        'services/api/direct' 'services/api/deep/direct' 'services/api/deep/build/file' \
        'services/api/deep/!literal' 'services/api/#literal' 'services/api/skip' \
        'blocked/ignored-child' 'libs/[app]/direct' 'libs/[app]/deep/direct' 'libs/[app]/deep/allow.env' \
        'absent-parent/no-such.env' 'absent-parent/free'; do
    if git -C "$repo" check-ignore --no-index -q -- "$key"; then expected=yes; else expected=no; fi
    check . "$key" "$expected"
done
cp "$repo/services/api/.gitignore" "$scratch/rules"
rm "$repo/services/api/.gitignore"
ln -s "$scratch/rules" "$repo/services/api/.gitignore"
if (cd "$repo" && "$binary" status services/api/test >/dev/null 2>&1); then
    echo 'Expected symlinked ignore file to be rejected' >&2
    exit 1
fi
printf '%s\n' 'Hierarchical ignore rules: scopes, order, ancestors, null matches and Git comparison passed.'
