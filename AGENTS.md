# AGENTS.md

Before changing fetch, read [Fetch](ARCHITECTURE.md#fetch) and commit `c67dd55`.
Before changing branch updates or autostash, read [Branch updates and worktrees](ARCHITECTURE.md#branch-updates-and-worktrees).
Before changing branch deletion or merge detection, read [Pruning](ARCHITECTURE.md#pruning).

## Commands

```sh
go test -race ./...                                         # required by CI
golangci-lint run
govulncheck ./...
actionlint                                                  # lint .github/workflows (local only; not run in CI)
mandoc -T lint -W warning man/git-sync.1                    # lint the man page (local only; not run in CI)
bunx --package renovate renovate-config-validator --strict  # validate .github/renovate.json
```

Run `git sync` only in disposable test repositories because it fetches and changes branches.

## CLI flags

- Before `--`, help and version requests exit 0 and take precedence over other arguments.
- `--` ends option parsing. Reject positional arguments, including any argument after `--`.
- Invalid input prints `error: <message>` plus usage to stderr and exits 1.
- Use `-h` for in-binary help. Git intercepts `git sync --help` to open the man page.
- Parse flags by hand in `processArgs`.
- Add cases to `TestProcessArgs` for every new flag.
- For user-visible CLI changes, update the relevant help text in `main.go`, `man/git-sync.1`, and `skills/git-sync/SKILL.md`.
- Update `README.md` when its usage examples or behavior summary change.

## Hard constraints

- Use `internal/gitw` for non-test Git operations.
- When adding a Git command or flag, check that it works with the minimum Git version in [README.md](README.md#installation).
- Use its `executor` for stdin, extra environment, or stdout-only output.
- Show the equivalent Git command above each call in `internal/gitw/gitw.go`, with flags, environment overrides, and argument placeholders.
- Reproduce lock, hook, or autostash failures with plain Git first.
- Preserve Git's recovery behavior.
- Surface any Git output that git-sync hides.
- Keep `git-sync` a thin wrapper around Git. Use Git's behavior as the default.
- If a change would diverge from Git's behavior, ask the user before implementing it.
- Keep `--no-tags --no-prune-tags` in [fetch](ARCHITECTURE.md#fetch).
- Use `gitw.FastForwardIn` in the worktree for [checked-out branches](ARCHITECTURE.md#branch-updates-and-worktrees).
- Preserve the [worktree skip conditions and merge output](ARCHITECTURE.md#branch-updates-and-worktrees).
- Require `--prune` for [branch deletion](ARCHITECTURE.md#pruning).
- Preserve the [branch retention safeguards](ARCHITECTURE.md#pruning).
- Preserve the [attribute isolation](ARCHITECTURE.md#pruning) in `mergeResult`.
- Update `s.worktrees` after a [prune branch switch](ARCHITECTURE.md#pruning).

## Testing

- Test what `git-sync` controls, such as which flags it passes and how it reports Git's result. For example, test that `git-sync` preserves Git's autostash conflict output and recovery path.
- Use `newRepos(t)` with `internal/gittest` for a bare remote and `local` and `peer` clones isolated from host Git configuration.
- Do not mock `gitw`.
- Drive changes through `peer`.
- Run sync from `local`.
- Assert actual ref state.
- For each new merge shape, add `main_test.go` coverage for both deletion and retention.
- Use unique, path-safe messages because `gittest.Repo.Commit` uses each message as a filename.
- Pass `withPrune` to `runSync` in tests that expect deletion.
