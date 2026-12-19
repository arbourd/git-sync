if (( BASH_VERSINFO[0] < 4 )); then
    return
fi

_git_sync() {
    local start=1 i index=$COMP_CWORD
    local candidate
    local -a args
    args=("${COMP_WORDS[@]}")
    if [[ -n ${__git_cmd_idx-} ]]; then
        args=("${words[@]}")
        index=$cword
        start=$((__git_cmd_idx + 1))
        compopt +o default +o bashdefault +o nospace 2>/dev/null
    fi
    COMPREPLY=()
    # Bash can split an invalid attached value at the equals sign.
    if [[ ${args[index]} == *=* || ${args[index-1]} == = ]]; then
        return
    fi
    for ((i = start; i < index; i++)); do
        [[ ${args[i]} == -- ]] && return
    done
    local options='-h --help -v --version --autostash --no-autostash --prune'
    while IFS= read -r candidate; do
        COMPREPLY+=("$candidate")
    done < <(compgen -W "$options" -- "${args[index]}")
}
complete -F _git_sync git-sync
