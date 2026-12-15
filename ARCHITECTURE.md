# ARCHITECTURE.md

`git-sync` fetches remotes and updates local branches through the installed Git executable. It can also prune merged branches whose upstreams disappeared. For the full command reference, see [README.md](README.md) and [man/git-sync.1](man/git-sync.1).

## Project structure

| Path | Responsibility |
| --- | --- |
| [main.go](main.go) | Reads flags, runs sync, and reports which branches it updates or skips. |
| [internal/gitw](internal/gitw) | Runs Git commands and reads their results. |
| [internal/gittest](internal/gittest) | Creates disposable repositories for tests. |

## Command flow

`internal/gitw` delegates ref lookup, fetch, merge, and branch changes to Git. Git reads remote configuration and handles authentication.

`sync` selects a main remote, records which worktrees hold each branch, and fetches the remotes it needs. For each local branch, it uses the upstream ref from Git or looks for a same-named branch on the main remote when there is no configured remote.

`mainRemote` prefers a remote whose default branch has a same-named local branch that tracks that remote. If none matches, it uses the only remote with a resolvable HEAD. The selected remote's default branch serves as the pruning baseline.

`sync` sends branches with an available upstream to `update`. It skips tracked branches when their remote could not be fetched or Git cannot map the upstream. If a fetched upstream disappeared, it warns or sends the branch to `prune` when pruning is enabled.

## Fetch

A fetch failure on the main remote stops the run.
A fetch failure on another remote produces a `could not fetch <remote>` warning. `git-sync` skips the branches that track that remote.

`gitw.Fetch` prunes stale remote-tracking refs. It passes `--no-tags --no-prune-tags` to disable automatic tag fetching and the tag mapping from `fetch.pruneTags`. Explicit mappings in `remote.<name>.fetch` still control which refs Git fetches and prunes.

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
Without either flag, `git-sync` uses `merge.autoStash`, defaults to off, and stops if the value is invalid.
If the stash conflicts when Git reapplies it, the branch stays updated and Git keeps the stash entry.

## Pruning

With `--prune`, `prune` checks whether a branch whose upstream disappeared is already merged into the main remote's default branch.

`prune` first checks whether the default branch contains the branch tip. Otherwise, `gitw.IsApplied` uses `git merge-tree --write-tree` to see whether a clean merge would leave the default branch unchanged. An empty diff from the merge base cannot establish a match.

If the test merge conflicts, `IsApplied` compares patch IDs against upstream history. A patch ID identifies changes in a diff. The comparison can match the whole branch diff or each commit in a branch without merge commits outside upstream.

`prune` keeps a branch when the merge test adds changes, the test is unavailable, or the patch IDs do not match. It also keeps branches that another worktree holds. To delete the current branch, `prune` first switches to the default branch and updates `s.worktrees`. If the default branch is in use elsewhere or the switch fails, the current branch stays.

`mergeResult` uses an empty `--attr-source` and disables global and system attributes so custom merge drivers cannot hide conflicts. A merge attribute in `$GIT_DIR/info/attributes` makes the test unavailable.

## Testing

[main_test.go](main_test.go) covers remote selection, worktree updates, autostash, and pruning against real repositories. [internal/gitw/gitw_test.go](internal/gitw/gitw_test.go) covers Git command behavior. The [internal/gittest](internal/gittest) fixtures isolate Git configuration and create a bare remote with local and peer clones.
