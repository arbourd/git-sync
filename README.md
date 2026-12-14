# git-sync

`git sync` updates eligible local branches across multiple remotes.

## Installation

Install with `brew`.

```console
$ brew install arbourd/tap/git-sync
```

Or install with Go.

```console
$ go install github.com/arbourd/git-sync@latest
```

Requires Git 2.43 or newer.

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

### Pruning

`--prune` force-deletes branches whose upstream is gone from their tracked remote
and whose changes are already in the main remote's default branch.
If sync cannot determine that the changes are present, it warns and keeps the branch.

Restore a deleted branch with `git branch <name> <sha>`.
Use the `was <sha>` from the output.

### Forks

After you push a branch to your fork, `git sync` can still warn that it `seems to contain unpushed commits`.
If the branch tracks `upstream/main`, sync compares it with the original project's `main`.

To track the branch you pushed to your fork (`origin`), run this from your local branch:

```sh
git branch --set-upstream-to=origin/<branch>
```

With the default `simple` push mode, these repository-local settings make new branches track `origin` on their first `git push`.

```sh
git config remote.pushDefault origin
git config branch.autoSetupMerge simple
git config push.autoSetupRemote true
```

## Development

See [ARCHITECTURE.md](ARCHITECTURE.md) for the code layout and sync flow.

## Agent skill

An [agent skill](skills/git-sync/SKILL.md) is included.

## License

`git-sync` is an extraction of the sync command from [github/hub](https://github.com/github/hub) and retains its original MIT license.
