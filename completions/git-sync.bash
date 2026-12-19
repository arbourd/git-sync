_git_sync() {
    local start=1 i index=$COMP_CWORD
    local legacy_git=0 candidate
    local -a args
    args=("${COMP_WORDS[@]}")
    if [[ -n ${__git_cmd_idx-} ]]; then
        args=("${words[@]}")
        index=$cword
        start=$((__git_cmd_idx + 1))
        if type compopt >/dev/null 2>&1; then
            compopt +o default +o bashdefault +o nospace 2>/dev/null
        else
            legacy_git=1
        fi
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
        if (( legacy_git )); then
            candidate="$candidate "
        fi
        COMPREPLY+=("$candidate")
    done < <(compgen -W "$options" -- "${args[index]}")
}
complete -F _git_sync git-sync
