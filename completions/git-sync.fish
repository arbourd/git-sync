complete -c git-sync -f
complete -c git-sync -l autostash -d 'Stash tracked changes temporarily'
complete -c git-sync -l no-autostash -d 'Disable autostash'
complete -c git-sync -l prune -d 'Delete merged branches whose upstream is gone'
complete -c git-sync -o h -l help -d 'Show help'
complete -c git-sync -o v -l version -d 'Show version'
