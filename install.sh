#!/usr/bin/env bash
# Standalone so this file can also be piped to Bash.
stowaway_fail() {
    printf 'Error: %s\n' "$1" >&2
    exit 1
}

stowaway_download() {
    local repo=makary-s/stowaway os arch asset url expected actual
    case "$(uname -s)" in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) stowaway_fail "Release builds support macOS and Linux." ;;
    esac
    case "$(uname -m)" in
        arm64|aarch64) arch=arm64 ;;
        x86_64|amd64) arch=amd64 ;;
        *) stowaway_fail "Release builds support arm64 and amd64." ;;
    esac
    asset=stowaway-$os-$arch
    url=https://github.com/$repo/releases/download/$tag

    if command -v gh >/dev/null && gh auth status --hostname github.com >/dev/null 2>&1; then
        gh release download "$tag" --repo "github.com/$repo" --dir "$stage" \
            --pattern "$asset" --pattern checksums.txt ||
            stowaway_fail "Check the release and your access with gh release list -R $repo."
    else
        local file
        for file in checksums.txt "$asset"; do
            curl -qfsSL --proto '=https' --proto-redir '=https' -o "$stage/$file" "$url/$file" ||
                stowaway_fail "Check the release URL. For private releases, run gh auth login and retry."
        done
    fi

    expected=$(awk -v file="$asset" '$2 == file { print $1 }' "$stage/checksums.txt")
    actual=$(stowaway_sha "$stage/$asset")
    [[ $expected =~ ^[0-9a-f]{64}$ && $expected == "$actual" ]] ||
        stowaway_fail "SHA-256 verification failed for $asset. Installation cancelled."
    chmod 755 "$stage/$asset"
    mv "$stage/$asset" "$stage/stowaway"
}

stowaway_sha() {
    local digest
    if command -v sha256sum >/dev/null; then
        digest=$(sha256sum < "$1") || return 1
    elif command -v shasum >/dev/null; then
        digest=$(shasum -a 256 < "$1") || return 1
    else
        stowaway_fail "Install sha256sum or shasum and retry."
    fi
    printf '%s\n' "${digest%% *}"
}

stowaway_identity() {
    if [[ -L $1 ]]; then
        local link
        link=$(readlink "$1") || return 1
        printf 'link %s\n' "$link"
    elif [[ -f $1 ]]; then
        stowaway_sha "$1"
    else
        return 1
    fi
}

stowaway_install() (
    set -eu
    local source_dir=$1 tag='' usage bin target receipt stage version identity
    shift
    if [[ -n $source_dir ]]; then
        usage='Usage: ./scripts/install-dev'
    else
        usage='Usage: ./install.sh --version v2.X.Y | --uninstall'
    fi
    if [[ ${1-} == --help || ${1-} == -h ]]; then
        printf '%s\n' "$usage"
        exit 0
    fi
    [[ ${HOME-} == /* && $HOME != / ]] || stowaway_fail "Set HOME to your home directory."
    bin=$HOME/.local/bin
    target=$bin/stowaway
    receipt=$bin/.stowaway-v2-install
    if [[ -z $source_dir && $# == 1 && $1 == --uninstall ]]; then
        if [[ ! -e $target && ! -L $target && ! -e $receipt && ! -L $receipt ]]; then
            printf 'Stowaway is already absent from %s\n' "$bin"
            exit 0
        fi
        [[ -f $receipt && ! -L $receipt ]] && identity=$(stowaway_identity "$target") &&
            [[ -n $identity && $identity == "$(cat "$receipt")" ]] ||
            stowaway_fail "Cannot verify ownership of $target. No files removed."
        rm "$target" "$receipt"
        printf 'Removed %s\nConfig, stores and integrations kept.\n' "$target"
        exit 0
    fi
    if [[ -n $source_dir ]]; then
        [[ $# == 0 ]] || stowaway_fail "$usage"
    else
        [[ $# == 2 && $1 == --version && $2 =~ ^v2\.[0-9]+\.[0-9]+$ ]] || stowaway_fail "$usage"
        tag=$2
    fi
    if [[ -e $target || -L $target || -e $receipt || -L $receipt ]]; then
        stowaway_fail "Existing installation or file in $bin. Inspect it before installing Stowaway v2."
    fi

    mkdir -p "$bin"
    stage=$(mktemp -d "$bin/.stowaway-install.XXXXXXXX")
    trap 'rm -rf "$stage"' EXIT
    if [[ -n $source_dir ]]; then
        command -v go >/dev/null || stowaway_fail "Install Go to build Stowaway from source."
        "$source_dir/scripts/build"
        ln -s "$source_dir/dist/stowaway" "$stage/stowaway"
        tag=dev
    else
        stowaway_download
    fi
    version=$("$stage/stowaway" --version) || stowaway_fail "Could not run the new binary."
    [[ $version == "stowaway $tag" ]] || stowaway_fail "Unexpected Stowaway version."
    stowaway_identity "$stage/stowaway" > "$stage/receipt"
    # Both entries are staged on the target filesystem. Never overwrite an
    # executable that appeared while the download or build was running.
    ln -P "$stage/receipt" "$receipt"
    if ! ln -P "$stage/stowaway" "$target"; then
        rm "$receipt"
        stowaway_fail "Could not install $target."
    fi
    printf 'Installed %s\n  %s\n' "$version" "$target"
    if [[ $(type -P stowaway || :) != "$target" ]]; then
        printf '\nTo use this installation first, run\n  export PATH="$HOME/.local/bin:$PATH"\n'
    fi
    printf '\nRun stowaway --help for commands or stowaway init --dry-run to preview setup.\n'
)

if [[ -z ${BASH_SOURCE[0]-} || ${BASH_SOURCE[0]} == "$0" ]]; then
    stowaway_install '' "$@"
fi
