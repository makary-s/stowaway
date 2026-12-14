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
    url=https://github.com/$repo/releases/latest/download
    if [[ -n $tag ]]; then
        url=https://github.com/$repo/releases/download/$tag
    fi

    if command -v gh >/dev/null && gh auth status --hostname github.com >/dev/null 2>&1; then
        gh release download ${tag:+"$tag"} --repo "github.com/$repo" --dir "$stage" \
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
    if command -v sha256sum >/dev/null; then
        actual=$(sha256sum < "$stage/$asset")
    elif command -v shasum >/dev/null; then
        actual=$(shasum -a 256 < "$stage/$asset")
    else
        stowaway_fail "Install sha256sum or shasum and retry."
    fi
    [[ $expected =~ ^[0-9a-f]{64}$ && $expected == "${actual%% *}" ]] ||
        stowaway_fail "SHA-256 verification failed for $asset. Installation cancelled."
    chmod 755 "$stage/$asset"
    mv "$stage/$asset" "$stage/stowaway"
}

stowaway_install() (
    set -eu
    local source_dir=$1 tag='' force=false uninstall=false usage bin target stage version
    shift
    if [[ -n $source_dir ]]; then
        usage='Usage: ./install-dev.sh [--force]'
    else
        usage='Usage: ./install.sh [--version vX.Y.Z] [--force] | --uninstall'
    fi
    while (( $# )); do
        case $1 in
            --help|-h) printf '%s\n' "$usage"; exit 0 ;;
            --force) force=true ;;
            --uninstall) uninstall=true ;;
            --version)
                [[ -z $tag && ${2-} =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] ||
                    stowaway_fail "Expected one version tag, e.g. --version v1.2.0"
                tag=$2
                shift ;;
            *) stowaway_fail "$usage" ;;
        esac
        shift
    done
    if [[ -n $source_dir && ( -n $tag || $uninstall == true ) ]]; then
        stowaway_fail "$usage"
    fi
    [[ ${HOME-} == /* && $HOME != / ]] || stowaway_fail "Set HOME to your home directory."
    bin=$HOME/.local/bin
    target=$bin/stowaway
    if [[ -d $target || ( -e $target && ! -f $target && ! -L $target ) ]]; then
        stowaway_fail "Unexpected entry at $target. Inspect it before retrying."
    fi
    if [[ $uninstall == true ]]; then
        [[ -z $tag && $force == false ]] || stowaway_fail "$usage"
        if [[ -L $target || -f $target ]]; then
            rm "$target"
            printf 'Removed %s\nConfig, stores and shell settings kept.\n' "$target"
        else
            printf 'Stowaway is already absent from %s\n' "$bin"
        fi
        exit 0
    fi
    if [[ $force == false ]]; then
        if [[ -L $target ]]; then
            if [[ -z $source_dir || $(readlink "$target") != "$source_dir/dist/stowaway" ]]; then
                stowaway_fail "$target is a link to $(readlink "$target"). Retry with --force to replace the link."
            fi
        elif [[ -f $target && -n $source_dir ]]; then
            stowaway_fail "$target is a regular file. Run ./install-dev.sh --force to replace it with a development link."
        fi
    fi

    mkdir -p "$bin"
    stage=$(mktemp -d "$bin/.stowaway-install.XXXXXXXX")
    trap 'rm -rf "$stage"' EXIT
    if [[ -n $source_dir ]]; then
        command -v go >/dev/null || stowaway_fail "Install Go to build Stowaway from source."
        (cd "$source_dir" && CGO_ENABLED=0 go build -o dist/stowaway .)
        ln -s "$source_dir/dist/stowaway" "$stage/stowaway"
    else
        stowaway_download
    fi
    version=$("$stage/stowaway" --version) || stowaway_fail "Could not run the new binary."
    if [[ -n $source_dir ]]; then
        [[ $version == 'stowaway dev' ]] || stowaway_fail "Unexpected development build."
    else
        [[ $version =~ ^stowaway\ v[0-9]+\.[0-9]+\.[0-9]+$ && ( -z $tag || $version == "stowaway $tag" ) ]] ||
            stowaway_fail "The downloaded binary does not match the requested release."
    fi
    mv -f "$stage/stowaway" "$target"
    printf 'Installed %s\n  %s\n' "$version" "$target"
    if [[ $(type -P stowaway || :) != "$target" ]]; then
        printf '\nTo use this installation first, run\n  export PATH="$HOME/.local/bin:$PATH"\n'
    fi
    printf '\nPreview changes in a project\n  stowaway --dry-run\n\nEnable Bash reminders\n  stowaway integrations install bash\n'
)

if [[ -z ${BASH_SOURCE[0]-} || ${BASH_SOURCE[0]} == "$0" ]]; then
    stowaway_install '' "$@"
fi
