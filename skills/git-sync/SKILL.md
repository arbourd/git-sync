---
name: git-sync
description: Sync local branches with `git sync` when the user asks to update, refresh, or pull all branches in a repository. Use `--prune` only on an explicit request to prune or delete merged branches.
---

# git-sync

`git sync` fetches and fast-forwards eligible local branches.

## Rules

1. Run `git sync` in the target repository or use `git -C <dir> sync`.
2. Use `--prune` only if the user explicitly asks to prune or delete merged branches. See Pruning.
3. Report updated and deleted branches, actionable warnings, and any error that stopped the run.

## Recipes

```sh
git sync
git sync --autostash  # stash and reapply tracked changes in the current worktree
git sync --prune      # also delete merged branches whose upstream is gone
```

Each changed branch prints its previous commit. Warnings go to stdout. Output includes ANSI color codes.

## Gotchas

- Sync fetches from the remote with a `<remote>/HEAD` ref, usually `origin`.
  If the ref is missing, set it with `git remote set-head origin -a`. Tags
  are neither fetched nor pruned.
- If a branch has no remote configured or uses a different remote, sync
  looks for the same branch name on the selected remote.
- Sync warns and skips branches with unpushed commits or diverged history.
- Sync fast-forwards a checked-out branch in its own worktree. It warns and
  skips branches held by multiple worktrees, branches with a Git operation
  underway, and failed fast-forwards. Tracked changes block updates unless
  autostash is enabled for the current worktree. Git blocks overwrites of
  non-ignored untracked files but can overwrite ignored files silently.
- Errors print `error: ...` to stderr and stop the run with exit status 1. Later branches in
  ASCII order may remain unsynced. Git 2.36 or newer is required to list worktrees.
- Use `git pull` to update a single branch.

## Autostash

The last of `--autostash` and `--no-autostash` wins. Without either flag, sync
uses `merge.autoStash` (default off). An invalid value is an error. Staged
changes come back unstaged unless `stash.index` is true.

Sync prints Git's autostash messages under the branch's "Updated" line. After
a conflict, the branch stays updated and Git keeps the `autostash` entry. With
`stash.index` enabled, the changes may exist only in the stash. On conflict,
use `git stash list` to identify the entry. Report the entry, branch, and
worktree.

## Pruning

Pruning force-deletes branches whose upstream is gone and whose changes are
already in the default branch, including rebase and squash merges. If sync
cannot verify the changes, it warns and keeps the branch. There is no dry run.

- Before pruning the current branch, sync switches to the default branch. If
  the switch fails, sync stops with an error. Branches checked out in another
  worktree are kept.
- Restore a branch with `git branch <name> <sha>` using the `was <sha>` from the output.

Use `git sync -h` for usage or `git sync --help` for the man page.
