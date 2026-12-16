# Source from an interactive Bash session.
[[ $- == *i* ]] || return 0

_stowaway_signal() {
    _STOWAWAY_SIGNAL=''
    if [[ -n ${_STOWAWAY_WATCH-} && -f $_STOWAWAY_WATCH && ! -L $_STOWAWAY_WATCH ]]; then
        LC_ALL=C IFS= read -r -n 512 _STOWAWAY_SIGNAL 2>/dev/null < "$_STOWAWAY_WATCH" || :
    fi
}

_stowaway_prompt() {
    local previous_status=$? signal=${_STOWAWAY_SIGNAL-} result rest
    _stowaway_signal
    if [[ $signal != "$_STOWAWAY_SIGNAL" ]]; then
        _STOWAWAY_STATE=''
    elif [[ ${_STOWAWAY_DIRECTORY-} == "$PWD" ]]; then
        return "$previous_status"
    fi
    _STOWAWAY_DIRECTORY=$PWD
    if result=$(command stowaway shell-hook --check 2>/dev/null <<< "${_STOWAWAY_STATE-}"); then
        _STOWAWAY_STATE=${result%%$'\n'*}
        _STOWAWAY_WATCH=''
        if [[ $result == *$'\n'* ]]; then
            rest=${result#*$'\n'}
            _STOWAWAY_WATCH=${rest%%$'\n'*}
            if [[ $rest == *$'\n'* ]]; then
                if [[ -t 2 && -z ${NO_COLOR-} && ${TERM-} != dumb ]]; then
                    printf '\033[33mWARN\033[39m \033[2m[stowaway]\033[22m %s\n' "${rest#*$'\n'}" >&2
                else
                    printf 'WARN [stowaway] %s\n' "${rest#*$'\n'}" >&2
                fi
            fi
        fi
        _stowaway_signal
    fi
    return "$previous_status"
}

# ble.sh runs PRECMD before prompt themes in PROMPT_COMMAND. Register
# before it draws the first prompt, even when it loads later in bashrc.
_stowaway_ble_init() {
    blehook 'PRECMD!=_stowaway_prompt'
}
if declare -F blehook >/dev/null; then
    _stowaway_ble_init
elif [[ " ${BLE_ONLOAD[*]-} " != *" _stowaway_ble_init "* ]]; then
    BLE_ONLOAD+=(_stowaway_ble_init)
fi

# Bash 5.1+ runs array elements individually. Older shells use one string.
if [[ $(declare -p PROMPT_COMMAND 2>/dev/null) == 'declare -a '* ]] &&
   (( BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1) )); then
    if [[ " ${PROMPT_COMMAND[*]} " != *" _stowaway_prompt "* ]]; then
        PROMPT_COMMAND=(_stowaway_prompt "${PROMPT_COMMAND[@]}")
    fi
else
    case $'\n'${PROMPT_COMMAND-}$'\n' in
        *$'\n_stowaway_prompt\n'*) ;;
        *) PROMPT_COMMAND="_stowaway_prompt${PROMPT_COMMAND:+$'\n'${PROMPT_COMMAND}}" ;;
    esac
fi
