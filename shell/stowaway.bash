# Source from an interactive Bash session.
[[ $- == *i* ]] || return 0

_stowaway_prompt() {
    local previous_status=$? root=$PWD branch='' info line
    while [[ ! -e "$root/.git" && ! -e "$root/.arc" ]]; do
        if [[ $root == / ]]; then
            _STOWAWAY_LAST_ROOT=''
            return "$previous_status"
        fi
        root=${root%/*}
        root=${root:-/}
    done

    if [[ -e "$root/.arc" ]]; then
        if info=$(command arc info 2>/dev/null); then
            while IFS= read -r line; do
                case $line in
                    'branch: '*) branch=${line#branch: }; break ;;
                esac
            done <<< "$info"
        fi
    else
        if ! branch=$(command git symbolic-ref --quiet HEAD 2>/dev/null); then
            # A detached HEAD has no branch. Moving between its commits is quiet.
            branch='(detached)'
        fi
    fi

    if [[ -n $branch && $root == "${_STOWAWAY_LAST_ROOT-}" &&
          -n ${_STOWAWAY_LAST_BRANCH-} && $branch != "$_STOWAWAY_LAST_BRANCH" ]]; then
        if command stowaway status --needs-attention >/dev/null 2>&1; then
            if [[ -t 1 && ${TERM-} != dumb && -z ${NO_COLOR+x} ]]; then
                printf '\033[1;36m%s\033[0m\n' 'stowaway status'
            else
                printf '%s\n' 'stowaway status'
            fi
        fi
    fi
    _STOWAWAY_LAST_ROOT=$root
    _STOWAWAY_LAST_BRANCH=$branch
    return "$previous_status"
}

# Bash 5.1+ runs array elements individually. Older shells use one string.
if [[ $(declare -p PROMPT_COMMAND 2>/dev/null) == 'declare -a '* ]] &&
   (( BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1) )); then
    if [[ ${PROMPT_COMMAND[0]-} != _stowaway_prompt ]]; then
        PROMPT_COMMAND=(_stowaway_prompt "${PROMPT_COMMAND[@]}")
    fi
else
    case ${PROMPT_COMMAND-} in
        _stowaway_prompt|_stowaway_prompt$'\n'*) ;;
        *) PROMPT_COMMAND="_stowaway_prompt${PROMPT_COMMAND:+$'\n'${PROMPT_COMMAND}}" ;;
    esac
fi
