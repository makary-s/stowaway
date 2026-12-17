# Source from interactive Bash with the absolute path to the trusted CLI.
[[ $- == *i* ]] || return 0
if [[ ${1-} != /* || ! -f $1 || ! -x $1 ]]; then
    printf '%s\n' 'Expected an absolute path to the Stowaway executable.' >&2
    return 1
fi

_stowaway_v2_cli=$1
_stowaway_v2_prompt() {
    local previous_status=$? event=notify message
    if [[ ${_stowaway_v2_directory-} != "$PWD" ]]; then
        event=enter
        _stowaway_v2_directory=$PWD
        _stowaway_v2_last=
    fi
    if ! message=$("$_stowaway_v2_cli" event "$event" </dev/null 2>/dev/null); then
        message='Stowaway unavailable. Run stowaway status.'
    fi
    if [[ -n $message && $message != "${_stowaway_v2_last-}" ]]; then
        printf '%s\n' "$message" >&2
    fi
    _stowaway_v2_last=$message
    return "$previous_status"
}

stowaway_disable() {
    local i
    if [[ $(declare -p PROMPT_COMMAND 2>/dev/null) == 'declare -a '* ]] &&
       (( BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1) )); then
        for i in "${!PROMPT_COMMAND[@]}"; do
            if [[ ${PROMPT_COMMAND[i]} == _stowaway_v2_prompt ]]; then
                unset 'PROMPT_COMMAND[i]'
            fi
        done
    else
        case ${PROMPT_COMMAND-} in
            _stowaway_v2_prompt) unset PROMPT_COMMAND ;;
            _stowaway_v2_prompt$'\n'*) PROMPT_COMMAND=${PROMPT_COMMAND#*$'\n'} ;;
        esac
    fi
    unset _stowaway_v2_cli _stowaway_v2_directory _stowaway_v2_last
}

if [[ $(declare -p PROMPT_COMMAND 2>/dev/null) == 'declare -a '* ]] &&
   (( BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1) )); then
    if [[ " ${PROMPT_COMMAND[*]-} " != *' _stowaway_v2_prompt '* ]]; then
        PROMPT_COMMAND=(_stowaway_v2_prompt "${PROMPT_COMMAND[@]}")
    fi
else
    case $'\n'${PROMPT_COMMAND-}$'\n' in
        *$'\n_stowaway_v2_prompt\n'*) ;;
        *) PROMPT_COMMAND="_stowaway_v2_prompt${PROMPT_COMMAND:+$'\n'${PROMPT_COMMAND}}" ;;
    esac
fi
