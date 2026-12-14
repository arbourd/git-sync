package gitw

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ldez/go-git-cmd-wrapper/v2/branch"
	"github.com/ldez/go-git-cmd-wrapper/v2/checkout"
	"github.com/ldez/go-git-cmd-wrapper/v2/config"
	"github.com/ldez/go-git-cmd-wrapper/v2/fetch"
	"github.com/ldez/go-git-cmd-wrapper/v2/git"
	"github.com/ldez/go-git-cmd-wrapper/v2/global"
	"github.com/ldez/go-git-cmd-wrapper/v2/merge"
	"github.com/ldez/go-git-cmd-wrapper/v2/revparse"
	"github.com/ldez/go-git-cmd-wrapper/v2/status"
	"github.com/ldez/go-git-cmd-wrapper/v2/types"
	"github.com/ldez/go-git-cmd-wrapper/v2/worktree"
)

// NewRange resolves a and b to a Range.
func NewRange(a, b string) (*Range, error) {
	// git rev-parse --quiet <a> <b>
	out, err := git.RevParse(revparse.Quiet, revparse.Args(a, b))
	if err != nil {
		return nil, errors.New(out)
	}

	lines := outputLines(out)
	if len(lines) != 2 {
		return nil, fmt.Errorf("cannot parse range %s..%s", a, b)
	}

	return &Range{lines[0], lines[1]}, nil
}

// Range is a pair of resolved revisions.
type Range struct {
	A string
	B string
}

// IsIdentical reports whether A and B are the same revision.
func (r *Range) IsIdentical() bool {
	return strings.EqualFold(r.A, r.B)
}

// IsAncestor reports whether A is an ancestor of B.
func (r *Range) IsAncestor() bool {
	// git merge-base --is-ancestor <A> <B>
	_, err := git.Raw("merge-base", func(g *types.Cmd) {
		g.AddOptions("--is-ancestor")
		g.AddOptions(r.A)
		g.AddOptions(r.B)
	})
	return err == nil
}

// IsApplied reports whether branch was rebased or squash merged into upstream.
//
// It errs towards false: a branch with no net change, or whose work can't be
// matched to upstream, is kept.
func IsApplied(branch, upstream string) bool {
	// git merge-base <upstream> <branch>
	base, err := git.Raw("merge-base", func(g *types.Cmd) {
		g.AddOptions(upstream)
		g.AddOptions(branch)
	})
	if err != nil {
		return false
	}
	base = strings.TrimSpace(base)

	// An empty diff cannot prove the branch was merged.
	// git diff --quiet <base> <branch>
	_, err = git.Raw("diff", func(g *types.Cmd) {
		g.AddOptions("--quiet")
		g.AddOptions(base)
		g.AddOptions(branch)
	})
	if err == nil {
		return false
	}

	switch mergeResult(branch, upstream) {
	case mergeSame:
		return true
	case mergeAdds, mergeUnavailable:
		// Patch IDs ignore where changes land. Use them only after a merge conflict.
		return false
	}

	// Check patches last to avoid scanning upstream history on a clean merge.
	ups, err := patchIDs("log", "-p", "--no-merges", base+".."+upstream)
	if err != nil {
		return false
	}

	// The patch log omits merge commits, so skip per-commit matching for these branches.
	// git rev-list --merges <upstream>..<branch>
	merges, err := git.Raw("rev-list", func(g *types.Cmd) {
		g.AddOptions("--merges")
		g.AddOptions(upstream + ".." + branch)
	})
	if err == nil && strings.TrimSpace(merges) == "" {
		ids, err := patchIDs("log", "-p", "--no-merges", base+".."+branch)
		if err == nil && len(ids) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(ups, id) }) {
			return true
		}
	}

	// Search upstream history because later edits can hide a squash.
	net, err := patchIDs("diff", base, branch)
	return err == nil && len(net) == 1 && slices.Contains(ups, net[0])
}

type mergeOutcome int

const (
	mergeConflict    mergeOutcome = iota
	mergeSame                     // the merge leaves upstream's tree unchanged
	mergeAdds                     // the merge adds changes to upstream
	mergeUnavailable              // the merge check was inconclusive
)

// mergeResult merges branch into upstream in memory and reports what that adds.
//
// Disable repository, global, and system attributes so custom merge drivers
// cannot hide conflicts.
// $GIT_DIR/info/attributes can't be turned off, so the check is unavailable
// when it mentions a merge attribute.
func mergeResult(branch, upstream string) mergeOutcome {
	if hasInfoMergeAttributes() {
		return mergeUnavailable
	}

	empty, err := emptyTree()
	if err != nil {
		return mergeUnavailable
	}

	// GIT_ATTR_NOSYSTEM=1 git --attr-source=<empty-tree> -c core.attributesFile=<os.DevNull> merge-tree --write-tree <upstream> <branch>
	out, err := git.Raw("merge-tree", func(g *types.Cmd) {
		g.AddBaseOptions("--attr-source=" + empty)
		g.AddBaseOptions("-c")
		g.AddBaseOptions("core.attributesFile=" + os.DevNull)
		g.AddOptions("--write-tree")
		g.AddOptions(upstream)
		g.AddOptions(branch)
		g.Executor = executor("", "GIT_ATTR_NOSYSTEM=1")
	})
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && exitErr.ExitCode() == 1 {
		return mergeConflict
	}
	if err != nil {
		return mergeUnavailable
	}
	// git rev-parse --quiet '<upstream>^{tree}'
	tree, err := git.RevParse(revparse.Quiet, revparse.Args(upstream+"^{tree}"))
	if err != nil {
		return mergeUnavailable
	}
	first, _, _ := strings.Cut(out, "\n")
	if strings.TrimSpace(first) == strings.TrimSpace(tree) {
		return mergeSame
	}
	return mergeAdds
}

// emptyTree returns the object id of the empty tree in the repo's object format.
// It's computed, not a constant, because a SHA-256 repo's empty tree isn't the SHA-1 one.
func emptyTree() (string, error) {
	// git hash-object -t tree /dev/null
	out, err := git.Raw("hash-object", func(g *types.Cmd) {
		g.AddOptions("-t")
		g.AddOptions("tree")
		g.AddOptions(os.DevNull)
		g.Executor = executor("")
	})
	if err != nil {
		return "", fmt.Errorf("empty tree: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// executor runs git with stdin and extra env, which the default executor can't.
// It returns stdout only, so stderr warnings can't end up in diffs or tree ids.
func executor(stdin string, env ...string) types.Executor {
	return func(ctx context.Context, name string, _ bool, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdin = strings.NewReader(stdin)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.Output()
		return string(out), err
	}
}

// hasInfoMergeAttributes reports whether $GIT_DIR/info/attributes mentions a merge attribute.
// When unsure it says yes.
func hasInfoMergeAttributes() bool {
	// git rev-parse --git-path info/attributes
	path, err := git.RevParse(revparse.GitPath("info/attributes"), git.CmdExecutor(executor("")))
	if err != nil {
		return true
	}
	content, err := os.ReadFile(strings.TrimSpace(path))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return err != nil || strings.Contains(string(content), "merge")
}

// patchIDs returns the verbatim patch-id of each patch in the output of git cmd args.
// Whitespace counts, so patches that differ only in whitespace don't match.
func patchIDs(cmd string, args ...string) ([]string, error) {
	// git <cmd> --no-ext-diff --no-textconv --no-color <args...>
	diff, err := git.Raw(cmd, func(g *types.Cmd) {
		for _, a := range slices.Concat([]string{"--no-ext-diff", "--no-textconv", "--no-color"}, args) {
			g.AddOptions(a)
		}
		g.Executor = executor("")
	})
	if err != nil {
		return nil, err
	}
	// git patch-id --verbatim (diff on stdin)
	out, err := git.Raw("patch-id", func(g *types.Cmd) {
		g.AddOptions("--verbatim")
		g.Executor = executor(diff)
	})
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, l := range outputLines(out) {
		if f := strings.Fields(l); len(f) > 0 {
			ids = append(ids, f[0])
		}
	}
	return ids, nil
}

// HasFile reports whether the ref named by joining segments with "/" exists.
func HasFile(segments ...string) bool {
	ref := strings.Join(segments, "/")

	// git rev-parse --quiet --verify <ref>
	_, err := git.RevParse(revparse.Quiet, revparse.Verify, revparse.Args(ref))
	return err == nil
}

// RemoteFromHead gets the remote where the HEAD is.
func RemoteFromHead() (string, error) {
	// git branch --remotes --color=never
	remotes, err := git.Branch(branch.Remotes, branch.Color("never"))
	if err != nil {
		return "", err
	}

	r := regexp.MustCompile(`(?m)^\s*(.+)/HEAD ->`)
	match := r.FindStringSubmatch(remotes)

	if len(match) < 2 {
		return "", fmt.Errorf("could not find a remote")
	}
	return match[1], nil
}

// BranchesWithRemotes returns a map of local branches to their remote.
func BranchesWithRemotes() (map[string]string, error) {
	// git config --get-regexp 'branch.*.remote'
	out, err := git.Config(config.GetRegexp("branch.*.remote", ""))
	if err != nil {
		// Exit 1 with no output means no branch has a remote configured.
		if strings.TrimSpace(out) == "" {
			return map[string]string{}, nil
		}
		return map[string]string{}, errors.New(out)
	}
	lines := outputLines(out)

	branchToRemote := map[string]string{}
	configRe := regexp.MustCompile(`^branch\.(.+?)\.remote (.+)`)
	for _, line := range lines {
		if matches := configRe.FindStringSubmatch(line); len(matches) > 0 {
			branchToRemote[matches[1]] = matches[2]
		}
	}

	return branchToRemote, nil
}

// LocalBranches gets a list of all local branches as a slice of strings.
func LocalBranches() ([]string, error) {
	// git for-each-ref "--format='%(refname:short)'" refs/heads/
	out, err := git.Raw("for-each-ref", func(g *types.Cmd) {
		g.AddOptions("--format='%(refname:short)'")
		g.AddOptions("refs/heads/")
	})
	if err != nil {
		return []string{}, errors.New(out)
	}

	lines := outputLines(out)
	for i := range lines {
		lines[i] = strings.Trim(lines[i], "'")
	}

	return lines, nil
}

// CurrentBranch gets the current local branch.
func CurrentBranch() string {
	// git rev-parse --abbrev-ref HEAD
	out, err := git.RevParse(revparse.AbbrevRef(""), revparse.Args("HEAD"))
	if err != nil {
		return ""
	}

	return strings.TrimSpace(out)
}

// ShortSHA returns the shortest unique abbreviation of rev, honoring core.abbrev.
func ShortSHA(rev string) (string, error) {
	// git rev-parse --short <rev>
	out, err := git.Raw("rev-parse", func(g *types.Cmd) {
		g.AddOptions("--short")
		g.AddOptions(rev)
		g.Executor = executor("")
	})
	if err != nil {
		return "", fmt.Errorf("short sha: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// DefaultBranch gets the default branch (like main) from the remote refs.
func DefaultBranch(remote string) (string, error) {
	ref := fmt.Sprintf("refs/remotes/%s/HEAD", remote)

	// git symbolic-ref refs/remotes/<remote>/HEAD
	out, err := git.Raw("symbolic-ref", func(g *types.Cmd) {
		g.AddOptions(ref)
	})
	if err != nil {
		return "", errors.New(out)
	}

	branch := strings.Replace(strings.TrimSpace(out), fmt.Sprintf("refs/remotes/%s/", remote), "", 1)
	return branch, nil
}

// IsGitDir reports whether Git can find a repository from the current directory.
func IsGitDir() bool {
	// git rev-parse --git-dir
	_, err := git.RevParse(revparse.GitDir)
	return err == nil
}

// Fetch fetches from remote and prunes stale refs according to its fetch refspecs.
//
// It disables automatic tag fetching and the tag mapping added by pruneTags
// to avoid failures when a remote tag moves. Explicit fetch refspecs still apply.
func Fetch(remote string) error {
	noPruneTags := func(g *types.Cmd) { g.AddOptions("--no-prune-tags") }
	// git fetch --prune --progress --no-tags --no-prune-tags <remote>
	out, err := git.Fetch(fetch.Prune, fetch.Progress, fetch.NoTags, noPruneTags, fetch.Remote(remote))
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(out), err)
	}
	return nil
}

// Upstream returns the full upstream ref of branch (like refs/remotes/origin/main).
// It errors if the branch has no upstream, including when it was deleted on the remote.
func Upstream(branch string) (string, error) {
	// git rev-parse --symbolic-full-name '<branch>@{upstream}'
	out, err := git.RevParse(revparse.SymbolicFullName, revparse.Args(branch+"@{upstream}"))
	if err != nil {
		return "", errors.New(out)
	}
	return strings.TrimSpace(out), nil
}

// HasMergeConfig reports whether branch has an upstream configured (branch.<name>.merge).
func HasMergeConfig(branch string) bool {
	// git config --get branch.<branch>.merge
	_, err := git.Raw("config", func(g *types.Cmd) {
		g.AddOptions("--get")
		g.AddOptions("branch." + branch + ".merge")
	})
	return err == nil
}

// Worktrees maps each checked out branch to the paths of the worktrees holding it.
// A worktree stopped mid-rebase or mid-bisect holds the branch it will return to.
func Worktrees() (map[string][]string, error) {
	// git worktree list --porcelain -z
	out, err := git.Worktree(worktree.List, worktree.Porcelain, func(g *types.Cmd) { g.AddOptions("-z") })
	if err != nil {
		return nil, errors.New(out)
	}

	trees := map[string][]string{}
	var path string
	for field := range strings.SplitSeq(out, "\x00") {
		key, val, _ := strings.Cut(field, " ")
		switch key {
		case "worktree":
			path = val
		case "branch":
			if b, ok := strings.CutPrefix(val, "refs/heads/"); ok {
				trees[b] = append(trees[b], path)
			}
		case "detached":
			if b := operationBranch(path); b != "" {
				trees[b] = append(trees[b], path)
			}
		}
	}
	return trees, nil
}

// gitDir returns the git directory of the worktree at dir.
func gitDir(dir string) (string, error) {
	// git -C <dir> rev-parse --absolute-git-dir
	out, err := git.RevParse(global.UpperC(dir), revparse.Args("--absolute-git-dir"))
	if err != nil {
		return "", errors.New(out)
	}
	return strings.TrimSpace(out), nil
}

// operationBranch returns the branch a rebase or bisect in dir will return to, or "".
func operationBranch(dir string) string {
	gd, err := gitDir(dir)
	if err != nil {
		return ""
	}
	for _, name := range []string{"rebase-merge/head-name", "rebase-apply/head-name"} {
		if branch, ok := strings.CutPrefix(readTrimmed(gd, name), "refs/heads/"); ok {
			return branch
		}
	}
	// BISECT_LOG distinguishes an active bisect from a stale BISECT_START.
	if _, err := os.Stat(filepath.Join(gd, "BISECT_LOG")); err != nil {
		return ""
	}
	return readTrimmed(gd, "BISECT_START")
}

// readTrimmed returns the trimmed contents of dir/name, or "" if it can't be read.
func readTrimmed(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(b))
}

// IsClean reports whether tracked files are unchanged. It returns false if status fails.
func IsClean(dir string) bool {
	// No optional locks: don't contend for index.lock with whatever is running in dir.
	// git -C <dir> --no-optional-locks status --porcelain --untracked-files=no
	out, err := git.Status(global.UpperC(dir), global.NoOptionalLocks, status.Porcelain(""), status.UntrackedFiles("no"))
	return err == nil && strings.TrimSpace(out) == ""
}

// InProgress reports whether a Git operation is underway in dir.
// It returns false if Git cannot resolve the worktree directory.
func InProgress(dir string) bool {
	gd, err := gitDir(dir)
	if err != nil {
		return false
	}

	for _, name := range []string{"rebase-merge", "rebase-apply", "BISECT_LOG", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer"} {
		if _, err := os.Stat(filepath.Join(gd, name)); err == nil {
			return true
		}
	}
	return false
}

// MergeAutoStash reads merge.autoStash, defaulting to false when unset.
func MergeAutoStash() (bool, error) {
	// git config --type=bool --default=false --get merge.autoStash
	out, err := git.Config(func(g *types.Cmd) {
		g.AddOptions("--type=bool")
		g.AddOptions("--default=false")
	}, config.Get("merge.autoStash", ""))

	if err != nil {
		return false, fmt.Errorf("read merge.autoStash: %s", strings.TrimSpace(out))
	}
	return strings.TrimSpace(out) == "true", nil
}

// FastForwardIn fast-forwards the worktree at dir to ref and returns Git's
// trimmed output. Git can report autostash and post-merge hook failures
// while exiting successfully.
func FastForwardIn(dir, ref string, autostash bool) (string, error) {
	flag := "--no-autostash"
	if autostash {
		flag = "--autostash"
	}

	// git -C <dir> merge --ff-only --quiet [--autostash | --no-autostash] <ref>
	out, err := git.Merge(global.UpperC(dir), merge.FfOnly, merge.Quiet, func(g *types.Cmd) {
		g.AddOptions(flag)
	}, merge.Commits(ref))
	if err != nil {
		return "", errors.New(out)
	}
	return strings.TrimSpace(out), nil
}

// UpdateRef points ref at target.
func UpdateRef(ref, target string) error {
	// git update-ref <ref> <target>
	out, err := git.Raw("update-ref", func(g *types.Cmd) {
		g.AddOptions(ref)
		g.AddOptions(target)
	})
	if err != nil {
		return errors.New(out)
	}
	return nil
}

// Checkout switches to the named branch.
func Checkout(name string) error {
	// git checkout --quiet <name>
	out, err := git.Checkout(checkout.Quiet, checkout.Branch(name))
	if err != nil {
		return errors.New(out)
	}
	return nil
}

// DeleteBranch force-deletes the named local branch.
func DeleteBranch(name string) error {
	// git branch -D <name>
	out, err := git.Branch(branch.DeleteForce, branch.BranchName(name))
	if err != nil {
		return errors.New(out)
	}
	return nil
}

func outputLines(output string) []string {
	output = strings.TrimSuffix(output, "\n")
	if output == "" {
		return []string{}
	}
	return strings.Split(output, "\n")
}

// Toplevel returns the root of the current worktree.
func Toplevel() (string, error) {
	// git rev-parse --show-toplevel
	out, err := git.RevParse(revparse.ShowToplevel)
	if err != nil {
		return "", errors.New(out)
	}
	return strings.TrimSpace(out), nil
}
