#compdef git-sync

_git_sync() {
    emulate -L zsh
    eval "$_comp_setup"
    local -a words=( "${words[@]}" )
    local CURRENT=$CURRENT
    if [[ -n ${__git_cmd_idx-} ]]; then
        words=( "${words[@]:$__git_cmd_idx}" )
        CURRENT=$((cword - __git_cmd_idx + 1))
    fi
    _arguments -S \
        '(-h --help)'{-h,--help}'[Show help]' \
        '(-v --version)'{-v,--version}'[Show version]' \
        '*--autostash[Stash tracked changes temporarily]' \
        '*--no-autostash[Disable autostash]' \
        '--prune[Delete merged branches whose upstream is gone]'
    # The Git wrapper falls back to files unless this command handles the request.
    if [[ -n ${__git_cmd_idx-} ]]; then
        _ret=0
    fi
    return 0
}

_git-sync() { _git_sync "$@"; }

if (( ${+compstate} )); then
    _git_sync "$@"
elif (( ${+functions[compdef]} )); then
    compdef _git_sync git-sync
fi
