#!/usr/bin/env bash
set -eu
root=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
source "$root/install.sh"
stowaway_install "$root" "$@"
