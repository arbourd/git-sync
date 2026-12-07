# git-sync

`git sync` updates all local branches from their remotes.

## Installation

Install with `brew`.

```console
$ brew install arbourd/tap/git-sync
```

Or install with Go.

```console
$ go install github.com/arbourd/git-sync@latest
```

Requires git 2.36 or newer.

## Usage

```console
$ git sync [options]
```

```console
# Fetch and fast-forward eligible local branches
$ git sync
Updated branch main (was 8915328).
Updated branch feature-123 (was 7c24329).
warning: 'wip' seems to contain unpushed commits

# Also delete merged branches whose upstream is gone
$ git sync --prune
Deleted branch feature-123 (was 7c24329).

# Sync another repository
$ git -C ~/src/my-repo sync
```

### Options

| Option            | Description                                   |
| ----------------- | --------------------------------------------- |
| `--autostash`     | Enable autostash for the current worktree     |
| `--no-autostash`  | Disable autostash                             |
| `--prune`         | Delete merged branches whose upstream is gone |
| `-h`, `--help`    | Show usage                                    |
| `-v`, `--version` | Show the version                              |
| `--`              | End of options                                |

Use `git sync -h` for usage or `git sync --help` for the man page.

### Behavior

`git sync` fetches from the remote with a `<remote>/HEAD` ref, usually
`origin`. It fast-forwards branches behind their upstream. If a branch has no remote configured
or uses a different remote, sync looks for the same branch name on the
selected remote. Tags are neither fetched nor pruned.

Sync warns and skips branches with unpushed commits or diverged history.

A checked-out branch is fast-forwarded in its own worktree. Sync warns and skips
updates if the worktree has a rebase, bisect, merge, cherry-pick or revert in
progress, or if the fast-forward fails. Tracked changes also block updates
unless autostash is enabled for the current worktree. A branch checked out in
several worktrees is always left alone.

Git blocks a fast-forward that would overwrite a non-ignored untracked file.
Git can overwrite ignored untracked files without warning.

### Autostash

Autostash saves and reapplies tracked changes around a fast-forward in the
current worktree. Staged changes come back unstaged unless `stash.index` is true.

The last autostash flag wins. Without either flag, sync uses `merge.autoStash`
(default off). An invalid value is an error.

Sync prints Git's autostash messages under the branch's "Updated" line. After
a conflict, the branch stays updated and Git keeps the `autostash` entry.
Conflicts usually appear in the worktree. With `stash.index` enabled, the
changes may exist only in the stash.

### Pruning

`--prune` force-deletes branches whose upstream is gone and whose changes are
already in the default branch. This includes merge, rebase, and squash
merges. If sync cannot verify the changes, it warns and keeps the branch.
There is no dry run.

Before pruning the current branch, sync switches to the default branch. If
the switch fails, sync stops with an error.

Restore a deleted branch with `git branch <name> <sha>`, using the `was <sha>` from the output.

## Agent skill

An [agent skill](skills/git-sync/SKILL.md) is included.

## License

`git-sync` is an extraction of the sync command from [github/hub](https://github.com/github/hub) and retains its original MIT license.
