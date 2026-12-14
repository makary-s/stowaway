#!/usr/bin/env bash
# Real binaries, disposable HOME, no network requests to GitHub.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd -P)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
scratch=$(cd "$scratch" && pwd -P)
repo="$scratch/source tree"
mkdir -p "$repo" "$scratch/bin" "$scratch/assets"
cd "$root"
cp -R main.go go.mod go.sum internal shell install.sh install-dev.sh "$repo/"
go_root=$(go env GOROOT)
cache=$(go env GOCACHE)
modules=$(go env GOMODCACHE)
export GOCACHE=$cache GOMODCACHE=$modules HOME="$scratch/user home" GOPROXY=off
export PATH="$scratch/bin:$go_root/bin:/usr/bin:/bin"
export ASSETS="$scratch/assets"
bin="$HOME/.local/bin/stowaway"
mkdir -p "$HOME/.config/stowaway" "$HOME/.local/share/stowaway"
echo config > "$HOME/.config/stowaway/stowaway.yaml"
echo data > "$HOME/.local/share/stowaway/file"
echo startup > "$HOME/.bashrc"
asset="stowaway-$(go env GOOS)-$(go env GOARCH)"
CGO_ENABLED=0 go build -ldflags="-X main.version=v1.2.3" -o "$ASSETS/$asset" .
(cd "$ASSETS" && (if command -v sha256sum >/dev/null; then sha256sum "$asset"; else shasum -a 256 "$asset"; fi) > checksums.txt)
cat > "$scratch/bin/curl" <<'CURL'
#!/bin/bash
set -eu
while [[ $1 != -o ]]; do shift; done
echo "$3" >> "$ASSETS/urls"
cp "$ASSETS/${3##*/}" "$2"
CURL
cat > "$scratch/bin/gh" <<'GH'
#!/bin/bash
set -eu
[[ ${AUTH-} == yes ]] || exit 1
[[ $1 == auth ]] && exit 0
[[ $1 == release && $2 == download && $3 == v1.2.3 ]]
while [[ $1 != --dir ]]; do shift; done
cp "$ASSETS"/stowaway-* "$ASSETS/checksums.txt" "$2/"
GH
chmod +x "$scratch/bin/"*
cd "$scratch"
bash < "$repo/install.sh" > report
grep -F 'export PATH=' report
test "$("$bin" --version)" = 'stowaway v1.2.3'
grep -Fx "https://github.com/makary-s/stowaway/releases/latest/download/$asset" "$ASSETS/urls"
export PATH="$HOME/.local/bin:$PATH"
bash -s -- --version v1.2.3 < "$repo/install.sh"
grep -Fx "https://github.com/makary-s/stowaway/releases/download/v1.2.3/$asset" "$ASSETS/urls"
AUTH=yes "$repo/install.sh" --version v1.2.3
if "$repo/install.sh" --version v1.2.4; then exit 1; fi
if "$repo/install.sh" --version ../bad; then exit 1; fi
if "$repo/install-dev.sh"; then exit 1; fi
test ! -L "$bin"
"$repo/install-dev.sh" --force
"$repo/install-dev.sh"
test -L "$bin"
test "$("$bin" --version)" = 'stowaway dev'
if "$repo/install.sh"; then exit 1; fi
cp "$ASSETS/$asset" "$scratch/backup"
printf 'corrupt' >> "$ASSETS/$asset"
if "$repo/install.sh" --force; then exit 1; fi
test -L "$bin"
test "$("$bin" --version)" = 'stowaway dev'
"$repo/install.sh" --uninstall
test ! -L "$bin"
test -x "$repo/dist/stowaway"
mv "$scratch/backup" "$ASSETS/$asset"
"$repo/install-dev.sh"
"$repo/install.sh" --force
test ! -L "$bin"
test "$("$bin" --version)" = 'stowaway v1.2.3'
test "$("$repo/dist/stowaway" --version)" = 'stowaway dev'
"$repo/install.sh" --uninstall
"$repo/install.sh" --uninstall
test ! -e "$bin"
test "$(cat "$HOME/.config/stowaway/stowaway.yaml")" = config
test "$(cat "$HOME/.local/share/stowaway/file")" = data
test "$(cat "$HOME/.bashrc")" = startup
test -z "$(find "$HOME/.local/bin" -name '.stowaway-install.*')"

# Install from a private release without a checkout, network or real VS Code.
cd "$scratch"
if PATH="$scratch/bin" "$ASSETS/$asset" integrations install vscode; then exit 1; fi
cat > "$scratch/bin/code" <<'CODE'
#!/bin/bash
case "$1" in
    --install-extension) [[ -s $2 && $3 == --force ]] && printf '%s' "$2" > "$ASSETS/temp-vsix" ;;
    --list-extensions) echo "${INSTALLED-another.stowaway@1.2.3}" ;;
    *) exit 1 ;;
esac
CODE
cat > "$scratch/bin/gh" <<'GH'
#!/bin/bash
set -eu
if [[ $1 == api ]]; then
    printf '2026-04-04T00:00:00Z\tv1.2.3\n'
    [[ -z ${NO_EXTENSION-} ]] || exit 0
    printf '2026-02-02T00:00:00Z\tvscode-v0.1.0\n2026-03-03T00:00:00Z\tvscode-v0.2.0\n2026-01-01T00:00:00Z\tvscode-v0.0.1\n'
    exit 0
fi
[[ $1 == release && $2 == download && $3 == vscode-v0.2.0 ]]
while [[ $1 != --dir ]]; do shift; done
/bin/cp "$ASSETS"/{stowaway.vsix,checksums.txt} "$2/"
GH
chmod +x "$scratch/bin/code"
echo vsix > "$ASSETS/stowaway.vsix"
(cd "$ASSETS" && (if command -v sha256sum >/dev/null; then sha256sum stowaway.vsix; else shasum -a 256 stowaway.vsix; fi) > checksums.txt)
install_vscode() {
    PATH="$scratch/bin" "$ASSETS/$asset" integrations install vscode
}
if NO_EXTENSION=yes install_vscode; then exit 1; fi
test ! -e "$ASSETS/temp-vsix"
# A successful subprocess exit alone does not confirm installation.
if install_vscode; then exit 1; fi
test -s "$ASSETS/temp-vsix"
test ! -e "$(cat "$ASSETS/temp-vsix")"
INSTALLED=makary-s.stowaway@0.2.0 install_vscode
rm "$ASSETS/temp-vsix"
echo corrupt >> "$ASSETS/stowaway.vsix"
if install_vscode; then exit 1; fi
test ! -e "$ASSETS/temp-vsix"
