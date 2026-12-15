# git-sync

`git sync` updates eligible local branches across multiple remotes.

## Installation

Requires Git 2.43 or newer.

Install with Homebrew.

```sh
brew install arbourd/tap/git-sync
```

Or install with Go.

```sh
go install github.com/arbourd/git-sync@latest
```

## Usage

Run these commands from a Git repository.

### Update local branches

Fetch updates and fast-forward eligible local branches.

```sh
git sync
```

### Prune merged branches

`--prune` force-deletes branches whose upstream is gone from their tracked remote
and whose changes are already in the main remote's default branch.
If git-sync cannot find the changes in the default branch, it warns and keeps the branch.

```sh
git sync --prune
```

Restore a deleted branch with `git branch <name> <sha>`.
Use the `was <sha>` from the output.

### Track a branch on your fork

If your branch tracks `upstream/main`, `git sync` can warn about unpushed commits even after you push to your fork.
To track the branch on your fork instead, run this from your local branch.

```sh
git branch --set-upstream-to=origin/<branch>
```

## Documentation

Run `git sync -h` for usage. If you installed the man page, run `git sync --help` to read it.
See [ARCHITECTURE.md](ARCHITECTURE.md) for an overview of the code.

## Agent skill

See the [`git-sync` agent skill](skills/git-sync/SKILL.md).

## License

[MIT License](LICENSE)

`git-sync` comes from the sync command in [github/hub](https://github.com/github/hub).
