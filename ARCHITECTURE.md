# git-sync architecture

`git-sync` is a Go command-line tool that calls the installed Git executable to update local branches.

## Project structure

| Path | Responsibility |
| --- | --- |
| [main.go](main.go) | Reads flags, runs sync, and reports which branches it updates or skips. |
| [internal/gitw](internal/gitw) | Runs Git commands and reads their results. |
| [internal/gittest](internal/gittest) | Creates disposable repositories for tests. |
| [main_test.go](main_test.go) | Tests sync against real repositories. |
| [man/git-sync.1](man/git-sync.1) | Documents command behavior and recovery steps. |
| [skills/git-sync/SKILL.md](skills/git-sync/SKILL.md) | Guides agents that run git-sync. |

## Sync flow

The local Git repository stores refs, configuration, and stash entries.
`git-sync` reads and changes that state through `internal/gitw`.

`sync` follows this sequence.

1. `sync` selects the remote with a `<remote>/HEAD` ref and finds its default branch.
2. `sync` records which worktrees hold each branch, then fetches once.
3. `upstream` reads the configured upstream if the branch tracks the selected remote. Otherwise, it looks for the same branch name on that remote.
4. If an upstream exists, `sync` calls `update`. If the configured upstream is gone and the user passes `--prune`, `sync` calls `prune`.

Sync warns and skips branches with unpushed commits or diverged history. The first error that reaches `sync` stops the run.

## Fetch

`gitw.Fetch` prunes stale remote-tracking refs.
It passes `--no-tags --no-prune-tags` to disable automatic tag fetching and the tag mapping added by `fetch.pruneTags`.
That mapping can cause a fetch to fail if a remote tag and its local counterpart point to different objects.

Git still uses the refspecs in `remote.<name>.fetch`.
A refspec maps a remote ref to a local ref.
Its source determines which remote tags Git can fetch.
Its destination determines which stale local tags Git can prune.

## Branch updates and worktrees

If no worktree holds the branch, `update` uses `git update-ref`.
For a checked-out branch, `updateIn` calls `gitw.FastForwardIn` in its worktree.
The wrapper runs `git merge --ff-only` to update the branch, index, and files together.

`update` skips branches that more than one worktree holds.
`updateIn` skips worktrees where `gitw.InProgress` is true.
`updateIn` uses `gitw.IsClean` to detect tracked changes unless autostash is on for the current worktree.
On a skip, `git-sync` warns and continues to the next branch.
After a successful merge, `git-sync` prints Git's output under the branch's "Updated" line.
If the merge fails, `git-sync` includes Git's output in the warning and continues.

Autostash saves tracked changes before a fast-forward in the current worktree and reapplies them afterward.
The last of `--autostash` and `--no-autostash` takes precedence.
Without either flag, sync uses `merge.autoStash`, defaults to off, and stops if the value is invalid.
If the stash conflicts when Git reapplies it, the branch stays updated and Git keeps the stash entry.

## Pruning

`prune` first tests whether the remote default branch contains the branch tip.
If that test fails, `gitw.IsApplied` looks for changes that a rebase or squash can carry over.
In that test, a branch with no net change from the merge base stays because an empty diff cannot prove that a merge occurred.

`mergeResult` uses `git merge-tree --write-tree` to test the merge.
If a clean merge leaves the remote default branch unchanged, `IsApplied` treats the changes as present.
If a clean merge adds changes, `prune` keeps the branch.
`prune` also keeps the branch if the merge test is unavailable or `IsApplied` cannot establish a match.

A patch ID identifies the changes in a diff and ignores their location.
`IsApplied` compares patch IDs only if the merge test reports a conflict.
If the branch has no merge commits outside upstream, `IsApplied` can match each commit against upstream history.
It can also match the whole branch diff against a patch in upstream history.

`mergeResult` uses an empty `--attr-source` and disables global and system attributes. This prevents custom merge drivers from hiding conflicts.
If `$GIT_DIR/info/attributes` contains a merge attribute, `mergeResult` reports that it cannot run the merge test.

`prune` keeps branches that another worktree holds.
If another worktree holds the default branch, `prune` keeps the current branch.
Before `prune` deletes the current branch, it switches to the default branch and updates `s.worktrees`.
If the switch fails, sync stops before deleting the branch.
