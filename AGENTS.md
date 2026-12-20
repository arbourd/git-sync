# AGENTS.md

## Change behavior

- Before changing fetch, read [Fetch](ARCHITECTURE.md#fetch) and commit `c67dd55`. Preserve `--no-tags --no-prune-tags`.
- Before changing branch updates or autostash, read [Branch updates and worktrees](ARCHITECTURE.md#branch-updates-and-worktrees). Preserve the worktree checks and Git recovery behavior.
- Before changing branch deletion or merge detection, read [Pruning](ARCHITECTURE.md#pruning). Preserve the `--prune` gate, branch retention rules, attribute isolation, and worktree map updates.
- Use `internal/gitw` for Git operations outside tests. Use its `executor` for stdin, extra environment, or stdout-only output. Show the equivalent command above each Git call in [internal/gitw/gitw.go](internal/gitw/gitw.go), including flags, environment overrides, and argument placeholders.
- Reproduce lock, hook, and autostash failures with plain Git first. Use Git behavior as the default and ask before diverging. Surface Git output from fetch, update, and prune.
- Parse flags in `processArgs`. Reject operands, including those after `--`. Cover each new flag in `TestProcessArgs`.

## Test locally

- Run `git sync` only in disposable repositories because it fetches and changes branches.
- Use `newRepos(t)` with real Git. Drive changes through `peer`, run sync from `local`, and assert the resulting refs. Use unique, path-safe commit messages because fixtures use them as filenames.
- For each new merge shape, test branch deletion and retention. Pass `withPrune` in tests that expect deletion.

## Update CLI documentation

- For user-facing CLI changes, update the affected `usage` text in `main.go`, [man page](man/git-sync.1), [README](README.md), and [bundled skill](skills/git-sync/SKILL.md).
- For new Git commands or flags, verify compatibility with the minimum Git version in [Installation](README.md#installation).

## Validate changes

For GoReleaser changes, run `goreleaser check`. If archive contents change, use a local snapshot to make sure the archive includes the agent skill under `skills/`.

For Go changes, run these checks before reporting completion.

```sh
go vet ./...
go test -race ./...
golangci-lint run
govulncheck ./...
```

Report failures or skipped checks.

- For man-page changes, run `mandoc -T lint -W warning man/git-sync.1`.
- For workflow changes, run `actionlint`.
- For changes to `.github/renovate.json`, run `bunx --package renovate renovate-config-validator --strict`.

## GitHub Release

Use the installed `github-release` skill. Agents must never push tags or publish releases.

Include commits that change the `git-sync` command, flags, behavior, or output, or the installed files under `completions/`, `man/`, and `skills/`. Skip commits that change only tests, `README.md`, `AGENTS.md`, `ARCHITECTURE.md`, `.agents/`, `.github/`, or Go module and Renovate updates that do not change behavior.
