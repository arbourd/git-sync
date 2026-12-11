package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/arbourd/git-sync/internal/gittest"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var withPrune = options{prune: true}

// runSync calls sync() from the current directory and returns its error along
// with everything it printed to stdout, ANSI colors stripped.
func runSync(t *testing.T, opts options) (string, error) {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()
	defer r.Close()
	defer w.Close() // no-op after the explicit Close; unblocks the reader if sync panics

	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()

	syncErr := sync(opts)
	if err := w.Close(); err != nil {
		t.Fatalf("close pipe: %v", err)
	}
	return ansi.ReplaceAllString(<-done, ""), syncErr
}

func mustSync(t *testing.T, opts options) string {
	t.Helper()
	out, err := runSync(t, opts)
	if err != nil {
		t.Fatalf("sync() error: %v\noutput: %s", err, out)
	}
	return out
}

// newRepos returns a clone to sync and a peer to push upstream changes.
func newRepos(t *testing.T) (local, peer *gittest.Repo) {
	t.Helper()
	remote := gittest.NewBare(t)
	return remote.Clone(t), remote.Clone(t)
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commitFile(t *testing.T, r *gittest.Repo, name, content, msg string) string {
	t.Helper()
	writeFile(t, r.Dir, name, content)
	r.Git(t, "add", name)
	r.Git(t, "commit", "-m", msg)
	return r.Git(t, "rev-parse", "HEAD")
}

// pushCommit commits a new file named msg on branch in peer, pushes it, and returns its SHA.
func pushCommit(t *testing.T, peer *gittest.Repo, branch, msg string) string {
	t.Helper()
	peer.Checkout(t, branch)
	sha := peer.Commit(t, msg)
	peer.Push(t, "origin", branch)
	return sha
}

// track fetches and creates a local branch tracking origin/branch.
func track(t *testing.T, local *gittest.Repo, branch string) {
	t.Helper()
	local.Git(t, "fetch", "origin")
	local.Git(t, "branch", "--track", branch, "origin/"+branch)
}

// publish creates branch at peer's HEAD, pushes it, and tracks it in local.
func publish(t *testing.T, peer, local *gittest.Repo, branch string) {
	t.Helper()
	peer.CreateBranch(t, branch)
	peer.Push(t, "origin", branch)
	track(t, local, branch)
}

// refSHA returns the branch tip, or "" if the branch is absent.
func refSHA(t *testing.T, r *gittest.Repo, branch string) string {
	t.Helper()
	return r.Git(t, "for-each-ref", "--format=%(objectname)", "refs/heads/"+branch)
}

func wantRef(t *testing.T, r *gittest.Repo, branch, want string) {
	t.Helper()
	if got := refSHA(t, r, branch); got != want {
		t.Errorf("%s = %q, want %q", branch, got, want)
	}
}

func wantOutput(t *testing.T, out, want string) {
	t.Helper()
	if !strings.Contains(out, want) {
		t.Errorf("output = %q, want it to contain %q", out, want)
	}
}

func currentBranch(t *testing.T, r *gittest.Repo) string {
	t.Helper()
	return r.Git(t, "rev-parse", "--abbrev-ref", "HEAD")
}

func TestSync_FastForward(t *testing.T) {
	tests := []struct {
		name    string
		tracked bool
		current bool
	}{
		{name: "tracked branch", tracked: true},
		{name: "current branch", tracked: true, current: true},
		// branchToRemote is unset, so sync() falls back to the matching remote ref.
		{name: "untracked branch with matching remote"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local, peer := newRepos(t)
			peer.CreateBranch(t, "feature")
			peer.Push(t, "origin", "feature")
			local.Git(t, "fetch", "origin")
			if tt.tracked {
				local.Git(t, "branch", "--track", "feature", "origin/feature")
			} else {
				local.CreateBranch(t, "feature")
			}
			wantBranch := "main"
			if tt.current {
				local.Checkout(t, "feature")
				wantBranch = "feature"
			}
			oldSHA := refSHA(t, local, "feature")
			newSHA := pushCommit(t, peer, "feature", "feature more")

			local.Chdir(t)
			out := mustSync(t, options{})

			wantOutput(t, out, "Updated branch feature (was "+oldSHA[:7]+")")
			wantRef(t, local, "feature", newSHA)
			if got := currentBranch(t, local); got != wantBranch {
				t.Errorf("current branch = %q, want %q", got, wantBranch)
			}
			if got := local.Git(t, "status", "--porcelain"); got != "" {
				t.Errorf("status = %q, want clean", got)
			}
		})
	}
}

func TestSync_NoTrackingConfigAtAll(t *testing.T) {
	local, peer := newRepos(t)
	local.Git(t, "config", "--unset", "branch.main.remote")
	local.Git(t, "config", "--unset", "branch.main.merge")
	newSHA := pushCommit(t, peer, "main", "main more")

	local.Chdir(t)
	mustSync(t, options{})

	wantRef(t, local, "main", newSHA)
}

func TestSync_NothingToUpdateIsSilent(t *testing.T) {
	local := gittest.NewBare(t).Clone(t)
	local.CreateBranch(t, "solo") // no matching remote branch
	sha := refSHA(t, local, "main")

	local.Chdir(t)
	if out := mustSync(t, options{}); out != "" {
		t.Errorf("output = %q, want none", out)
	}
	wantRef(t, local, "main", sha)
	wantRef(t, local, "solo", sha)
}

func TestSync_DivergedBranchWarnsAndKeeps(t *testing.T) {
	local, peer := newRepos(t)
	publish(t, peer, local, "feature")
	local.Checkout(t, "feature")
	localSHA := local.Commit(t, "local work")
	pushCommit(t, peer, "feature", "remote work")

	local.Chdir(t)
	out := mustSync(t, options{})

	wantOutput(t, out, "warning: 'feature' seems to contain unpushed commits")
	wantRef(t, local, "feature", localSHA)
}

func TestSync_MultipleBranchesAreHandledIndependently(t *testing.T) {
	local, peer := newRepos(t)
	for _, b := range []string{"behind", "merged", "ahead"} {
		publish(t, peer, local, b)
	}
	local.CreateBranch(t, "solo")
	soloSHA := refSHA(t, local, "solo")

	local.Checkout(t, "ahead")
	aheadSHA := local.Commit(t, "unpushed")
	local.Checkout(t, "main")

	behindSHA := pushCommit(t, peer, "behind", "behind more")
	peer.Push(t, "origin", "--delete", "merged")

	local.Chdir(t)
	out := mustSync(t, withPrune)

	wantOutput(t, out, "Updated branch behind")
	wantOutput(t, out, "Deleted branch merged")
	wantOutput(t, out, "warning: 'ahead' seems to contain unpushed commits")
	wantRef(t, local, "behind", behindSHA)
	wantRef(t, local, "merged", "")
	wantRef(t, local, "ahead", aheadSHA)
	wantRef(t, local, "solo", soloSHA)
}

func TestSync_Errors(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T, local *gittest.Repo)
		wantErr string
	}{
		{"not a git repository", func(t *testing.T, _ *gittest.Repo) { t.Chdir(t.TempDir()) }, "not a git repository"},
		{"no remote", func(t *testing.T, local *gittest.Repo) {
			local.Git(t, "remote", "remove", "origin")
		}, "could not find a remote"},
		{"fetch fails", func(t *testing.T, local *gittest.Repo) {
			local.Git(t, "remote", "set-url", "origin", filepath.Join(local.Dir, "does-not-exist"))
		}, "does-not-exist"},
		{"invalid merge.autoStash", func(t *testing.T, local *gittest.Repo) {
			local.Git(t, "config", "--local", "merge.autoStash", "invalid")
		}, "merge.autoStash"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local, peer := newRepos(t)
			oldSHA := refSHA(t, local, "main")
			pushCommit(t, peer, "main", "upstream")
			local.Chdir(t)
			tt.setup(t, local)

			out, err := runSync(t, options{})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("sync() error = %v, want it to contain %q\noutput: %s", err, tt.wantErr, out)
			}
			wantRef(t, local, "main", oldSHA)
			if got := local.Git(t, "stash", "list"); got != "" {
				t.Errorf("stash list = %q, want empty", got)
			}
			if got := local.Git(t, "status", "--porcelain"); got != "" {
				t.Errorf("status = %q, want clean", got)
			}
		})
	}
}

func TestSync_ForceMovedTagIsIgnored(t *testing.T) {
	local, peer := newRepos(t)

	// A moved tag would cause fetch.pruneTags to fail the fetch.
	local.Git(t, "config", "fetch.pruneTags", "true")
	peer.Git(t, "tag", "nightly")
	peer.Push(t, "origin", "nightly")
	local.Git(t, "fetch", "origin", "tag", "nightly")

	newSHA := pushCommit(t, peer, "main", "new nightly commit")
	peer.Git(t, "tag", "-f", "nightly")
	peer.Push(t, "origin", "nightly", "--force")

	local.Chdir(t)
	mustSync(t, options{})

	if got := local.Git(t, "rev-parse", "refs/remotes/origin/main"); got != newSHA {
		t.Errorf("origin/main = %q, want %q", got, newSHA)
	}
}

func TestSync_DeletedUpstreamWithoutPruneKeepsBranch(t *testing.T) {
	local, peer := newRepos(t)
	publish(t, peer, local, "feature")
	sha := refSHA(t, local, "feature")
	peer.Push(t, "origin", "--delete", "feature")

	local.Chdir(t)
	out := mustSync(t, options{})

	wantOutput(t, out, "warning: 'feature' was deleted on origin\n")
	wantRef(t, local, "feature", sha)
}

func TestSync_PruneCurrentBranchSwitchesToUpdatedDefault(t *testing.T) {
	local, peer := newRepos(t)
	publish(t, peer, local, "feature")
	local.Checkout(t, "feature")
	featureSHA := refSHA(t, local, "feature")

	// Pruning feature checks out main before sync reaches its update.
	peer.Push(t, "origin", "--delete", "feature")
	newMain := pushCommit(t, peer, "main", "main more")

	local.Chdir(t)
	out := mustSync(t, withPrune)

	wantOutput(t, out, "Deleted branch feature (was "+featureSHA[:7]+")")
	wantRef(t, local, "feature", "")
	wantRef(t, local, "main", newMain)
	if got := currentBranch(t, local); got != "main" {
		t.Errorf("current branch = %q, want main", got)
	}
	if got := local.Git(t, "status", "--porcelain"); got != "" {
		t.Errorf("status = %q, want clean", got)
	}
}

func TestSync_PruneStopsWhenSwitchFails(t *testing.T) {
	local, peer := newRepos(t)
	commitFile(t, peer, "shared.txt", "base\n", "add shared file")
	peer.Push(t, "origin", "main")
	publish(t, peer, local, "feature")
	local.Checkout(t, "feature")
	featureSHA := refSHA(t, local, "feature")

	commitFile(t, peer, "shared.txt", "upstream edit\n", "edit shared file")
	peer.Push(t, "origin", "main")
	peer.Push(t, "origin", "--delete", "feature")
	// Edit a file that differs on main to block checkout.
	writeFile(t, local.Dir, "shared.txt", "local edit\n")

	local.Chdir(t)
	if _, err := runSync(t, withPrune); err == nil {
		t.Fatal("sync() error = nil, want checkout failure")
	}

	wantRef(t, local, "feature", featureSHA)
	if got := currentBranch(t, local); got != "feature" {
		t.Errorf("current branch = %q, want feature", got)
	}
	if b, err := os.ReadFile(filepath.Join(local.Dir, "shared.txt")); err != nil || string(b) != "local edit\n" {
		t.Errorf("shared.txt = %q, %v, want the local edit", b, err)
	}
}

func TestSync_PruneKeepsBranchWithRemoteButNoUpstream(t *testing.T) {
	local := gittest.NewBare(t).Clone(t)
	// A remote alone does not establish an upstream branch.
	local.CreateBranch(t, "feature")
	local.Git(t, "config", "branch.feature.remote", "origin")
	sha := refSHA(t, local, "feature")

	local.Chdir(t)
	mustSync(t, withPrune)

	wantRef(t, local, "feature", sha)
}

// diverge commits base to name on main, then gives feature and main different edits of it.
func diverge(name, base, feature, main string) func(*testing.T, *gittest.Repo) {
	return func(t *testing.T, p *gittest.Repo) {
		commitFile(t, p, name, base, "base")
		p.CreateBranch(t, "feature")
		p.Checkout(t, "feature")
		commitFile(t, p, name, feature, "feature edit")
		p.Checkout(t, "main")
		commitFile(t, p, name, main, "main edit")
	}
}

// conflictingRebase rebase-merges the picked feature commits, then edits main
// on the line feature changed so merging feature conflicts.
func conflictingRebase(pick ...string) func(*testing.T, *gittest.Repo) {
	return func(t *testing.T, p *gittest.Repo) {
		commitFile(t, p, "f", "1\n2\n3\n", "base")
		p.CreateBranch(t, "feature")
		p.Checkout(t, "feature")
		commitFile(t, p, "f", "ONE\n2\n3\n", "one")
		p.Commit(t, "g.txt")
		p.Checkout(t, "main")
		// Give cherry-picked commits a new parent to force patch matching.
		p.Commit(t, "unrelated.txt")
		p.Git(t, append([]string{"cherry-pick"}, pick...)...)
		commitFile(t, p, "f", "UNO\n2\n3\n", "edit the same line")
		if p.Git(t, "merge-base", "feature", "main") == p.Git(t, "rev-parse", "feature") {
			t.Fatal("feature is an ancestor of main, so sync would skip the patch-id check")
		}
	}
}

func featureOneTwo(t *testing.T, p *gittest.Repo) {
	t.Helper()
	p.CreateBranch(t, "feature")
	p.Checkout(t, "feature")
	p.Commit(t, "a.txt")
	p.Commit(t, "b.txt")
	p.Checkout(t, "main")
}

func mergeDriver(t *testing.T, local *gittest.Repo) {
	local.Git(t, "config", "merge.ours.driver", "true")
}

func TestSync_PruneMergeShapes(t *testing.T) {
	const twoStanzas = "a\nb\nc\nd\ne\nf\nX\na\nb\nc\nd\ne\nf\n"
	tests := []struct {
		name        string
		peer        func(t *testing.T, p *gittest.Repo)
		local       func(t *testing.T, l *gittest.Repo)
		current     bool
		wantDeleted bool
	}{
		{
			name: "unmerged",
			peer: func(t *testing.T, p *gittest.Repo) {
				p.CreateBranch(t, "feature")
				p.Checkout(t, "feature")
				p.Commit(t, "feature work")
			},
		},
		{
			name: "unmerged current branch",
			peer: func(t *testing.T, p *gittest.Repo) {
				p.CreateBranch(t, "feature")
				p.Checkout(t, "feature")
				p.Commit(t, "feature work")
			},
			current: true,
		},
		{
			name: "squash merged",
			peer: func(t *testing.T, p *gittest.Repo) {
				featureOneTwo(t, p)
				p.Git(t, "merge", "--squash", "feature")
				p.Git(t, "commit", "-m", "squashed")
				p.Commit(t, "later")
			},
			wantDeleted: true,
		},
		{
			name: "rebase merged",
			peer: func(t *testing.T, p *gittest.Repo) {
				featureOneTwo(t, p)
				p.Git(t, "cherry-pick", "feature~1", "feature")
				p.Commit(t, "later")
			},
			wantDeleted: true,
		},
		{
			name: "squash merged then edited on main",
			peer: func(t *testing.T, p *gittest.Repo) {
				featureOneTwo(t, p)
				p.Git(t, "merge", "--squash", "feature")
				p.Git(t, "commit", "-m", "squashed")
				commitFile(t, p, "a.txt", "edited later", "edit a.txt")
			},
			wantDeleted: true,
		},
		{
			// Only merge-tree can match this change because main has no matching patch.
			name: "squash merged with extra edits",
			peer: func(t *testing.T, p *gittest.Repo) {
				featureOneTwo(t, p)
				p.Git(t, "merge", "--squash", "feature")
				commitFile(t, p, "extra.txt", "edited while merging", "squashed with extras")
			},
			wantDeleted: true,
		},
		{name: "rebase merged with conflicting edit", peer: conflictingRebase("feature~1", "feature"), wantDeleted: true},
		{name: "partly rebase merged with conflicting edit", peer: conflictingRebase("feature~1")},
		{
			name: "work only in merge commit",
			peer: func(t *testing.T, p *gittest.Repo) {
				p.CreateBranch(t, "feature")
				p.Checkout(t, "feature")
				p.Commit(t, "one")
				p.Checkout(t, "main")
				p.Commit(t, "other")
				p.Checkout(t, "feature")
				p.Git(t, "merge", "--no-ff", "--no-commit", "main")
				commitFile(t, p, "evil.txt", "only here", "merge main")
				p.Checkout(t, "main")
				p.Git(t, "cherry-pick", "feature^1")
			},
		},
		{
			name: "commits net to nothing",
			peer: func(t *testing.T, p *gittest.Repo) {
				p.CreateBranch(t, "feature")
				p.Checkout(t, "feature")
				p.Commit(t, "add")
				p.Git(t, "revert", "--no-edit", "HEAD")
				p.Checkout(t, "main")
			},
		},
		{name: "whitespace-only difference", peer: diverge("p.py", "if x:\n    y = 1\n", "if x:\n        y = 1\n", "if x:\n  y = 1\n")},
		{
			name: "merge driver in .gitattributes",
			peer: func(t *testing.T, p *gittest.Repo) {
				commitFile(t, p, ".gitattributes", "CHANGELOG merge=ours\n", "attributes")
				diverge("CHANGELOG", "base\n", "feature entry\n", "main entry\n")(t, p)
			},
			local: mergeDriver,
		},
		{
			name: "merge driver in info/attributes",
			peer: diverge("CHANGELOG", "base\n", "feature entry\n", "main entry\n"),
			local: func(t *testing.T, l *gittest.Repo) {
				mergeDriver(t, l)
				writeFile(t, l.Dir, ".git/info/attributes", "CHANGELOG merge=ours\n")
			},
		},
		{
			// Patch IDs match even when the patch lands elsewhere.
			name: "same change at another location",
			peer: diverge("f", twoStanzas, "a\nb\nc\nNEW\nd\ne\nf\nX\na\nb\nc\nd\ne\nf\n", "a\nb\nc\nd\ne\nf\nX\na\nb\nc\nNEW\nd\ne\nf\n"),
		},
		{
			// A merge attribute makes the merge-tree result unavailable.
			name:  "same change at another location with merge attribute",
			peer:  diverge("f", twoStanzas, "a\nb\nc\nNEW\nd\ne\nf\nX\na\nb\nc\nd\ne\nf\n", "a\nb\nc\nd\ne\nf\nX\na\nb\nc\nNEW\nd\ne\nf\n"),
			local: func(t *testing.T, l *gittest.Repo) { writeFile(t, l.Dir, ".git/info/attributes", "other merge=ours\n") },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local, peer := newRepos(t)
			tt.peer(t, peer)
			peer.Push(t, "origin", "main", "feature")
			track(t, local, "feature")
			if tt.local != nil {
				tt.local(t, local)
			}
			if tt.current {
				local.Checkout(t, "feature")
			}
			featureSHA := refSHA(t, local, "feature")
			peer.Push(t, "origin", "--delete", "feature")

			local.Chdir(t)
			out := mustSync(t, withPrune)

			if got := local.Git(t, "for-each-ref", "refs/remotes/origin/feature"); got != "" {
				t.Errorf("origin/feature = %q, want pruned", got)
			}
			if tt.wantDeleted {
				wantOutput(t, out, "Deleted branch feature (was "+featureSHA[:7]+")")
				wantRef(t, local, "feature", "")
				return
			}
			wantOutput(t, out, "warning: 'feature' was deleted on origin, but appears not merged into 'main'")
			wantRef(t, local, "feature", featureSHA)
			if tt.current {
				if got := currentBranch(t, local); got != "feature" {
					t.Errorf("current branch = %q, want feature (should not switch away from unmerged work)", got)
				}
			}
		})
	}
}

// worktreeSetup returns a clone holding main, plus a linked worktree to sync from.
// "other-branch" sorts after main so tests can check sync keeps going.
func worktreeSetup(t *testing.T) (local, peer, work *gittest.Repo) {
	t.Helper()
	local, peer = newRepos(t)
	publish(t, peer, local, "other-branch")

	dir := filepath.Join(t.TempDir(), "work")
	local.Git(t, "worktree", "add", "-b", "work", dir, "main")
	return local, peer, &gittest.Repo{Dir: dir}
}

// addWorktree adds a linked worktree on branch, even if it is already checked out elsewhere.
func addWorktree(t *testing.T, repo *gittest.Repo, branch string) {
	t.Helper()
	repo.Git(t, "worktree", "add", "--force", filepath.Join(t.TempDir(), "extra"), branch)
}

// stopRebase pauses a rebase onto main at the first commit.
func stopRebase(t *testing.T, repo *gittest.Repo) {
	t.Helper()
	repo.Git(t, "-c", "sequence.editor=sed -i.bak s/^pick/edit/", "rebase", "-i", "main")
	if _, err := os.Stat(repo.Git(t, "rev-parse", "--path-format=absolute", "--git-path", "rebase-merge")); err != nil {
		t.Fatalf("rebase did not stop: %v", err)
	}
}

type localChange uint8

const (
	noChange localChange = iota
	unstagedChange
	stagedChange
)

func TestSync_Autostash(t *testing.T) {
	const (
		localChangesWarning = "warning: 'main' not updated: %s has local changes\n"
		inProgressWarning   = "warning: 'main' not updated: %s has an operation in progress\n"
	)
	tests := []struct {
		name        string
		mode        autostashMode
		config      string
		change      localChange
		linked      bool
		inProgress  bool
		updated     bool
		wantWarning string
	}{
		{name: "dirty current worktree", mode: autostashOn, change: unstagedChange, updated: true},
		{name: "enabled by config", config: "true", change: unstagedChange, updated: true},
		{name: "flag disables config", mode: autostashOff, config: "true", change: unstagedChange, wantWarning: localChangesWarning},
		{name: "operation in progress", mode: autostashOn, inProgress: true, wantWarning: inProgressWarning},
		{name: "linked worktree mid-operation", mode: autostashOn, linked: true, inProgress: true, wantWarning: inProgressWarning},
		{name: "disabled by default", change: unstagedChange, wantWarning: localChangesWarning},
		{name: "dirty linked worktree", mode: autostashOn, config: "true", change: unstagedChange, linked: true, wantWarning: localChangesWarning},
		{name: "clean linked worktree", mode: autostashOn, config: "true", linked: true, updated: true},
		{name: "clean current worktree", mode: autostashOn, updated: true},
		{name: "staged change comes back unstaged", mode: autostashOn, change: stagedChange, updated: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local, peer, work := worktreeSetup(t)
			pushCommit(t, peer, "main", "tracked.txt")
			local.Git(t, "pull", "--ff-only")
			oldSHA := local.Git(t, "rev-parse", "HEAD")
			newSHA := pushCommit(t, peer, "main", "upstream change")

			if tt.change != noChange {
				writeFile(t, local.Dir, "tracked.txt", "local edit\n")
			}
			if tt.change == stagedChange {
				local.Git(t, "add", "tracked.txt")
			}
			if tt.inProgress {
				local.Git(t, "checkout", "--quiet", "-b", "side")
				local.Commit(t, "side change")
				local.Checkout(t, "main")
				local.Git(t, "merge", "--no-ff", "--no-commit", "side")
			}
			if tt.config != "" {
				local.Git(t, "config", "--local", "merge.autoStash", tt.config)
			}

			if tt.linked {
				work.Chdir(t)
			} else {
				local.Chdir(t)
			}
			out := mustSync(t, options{autostash: tt.mode})

			wantSHA := oldSHA
			if tt.updated {
				wantSHA = newSHA
				wantOutput(t, out, "Updated branch main ")
			}
			if tt.inProgress {
				local.Git(t, "rev-parse", "--verify", "MERGE_HEAD")
			}
			if tt.wantWarning != "" {
				wantOutput(t, out, fmt.Sprintf(tt.wantWarning, local.Git(t, "rev-parse", "--show-toplevel")))
			} else if strings.Contains(out, "warning:") {
				t.Errorf("output = %q, want no warnings", out)
			}
			wantRef(t, local, "main", wantSHA)
			if got := local.Git(t, "stash", "list"); got != "" {
				t.Errorf("stash list = %q, want empty", got)
			}
			switch {
			case tt.change != noChange:
				if b, err := os.ReadFile(filepath.Join(local.Dir, "tracked.txt")); err != nil || string(b) != "local edit\n" {
					t.Errorf("tracked.txt = %q, %v, want local edit", b, err)
				}
				if got := local.Git(t, "diff", "--cached", "--name-only"); got != "" {
					t.Errorf("staged files = %q, want none", got)
				}
			case !tt.inProgress:
				if got := local.Git(t, "status", "--porcelain"); got != "" {
					t.Errorf("status = %q, want clean", got)
				}
			}
		})
	}
}

func TestSync_AutostashConflict(t *testing.T) {
	for _, tt := range []struct {
		stashIndex string
		unmerged   string
		gitText    string
	}{
		{stashIndex: "false", unmerged: "tracked.txt", gitText: "resulted in conflicts"},
		// With stash.index=true, this conflict leaves the staged change only in the stash.
		{stashIndex: "true", gitText: "your changes are safe in the stash"},
	} {
		t.Run("stash.index="+tt.stashIndex, func(t *testing.T) {
			local, peer, _ := worktreeSetup(t)
			pushCommit(t, peer, "main", "tracked.txt")
			local.Git(t, "pull", "--ff-only")
			local.Git(t, "config", "stash.index", tt.stashIndex)
			oldSHA := local.Git(t, "rev-parse", "HEAD")

			writeFile(t, local.Dir, "tracked.txt", "local edit\n")
			local.Git(t, "add", "tracked.txt")
			newSHA := commitFile(t, peer, "tracked.txt", "upstream edit\n", "edit tracked file")
			peer.Push(t, "origin", "main")
			otherSHA := pushCommit(t, peer, "other-branch", "later branch update")

			t.Setenv("LC_ALL", "C")
			local.Chdir(t)
			out := mustSync(t, options{autostash: autostashOn})

			wantRef(t, local, "main", newSHA)
			wantRef(t, local, "other-branch", otherSHA)
			if got := local.Git(t, "diff", "--name-only", "--diff-filter=U"); got != tt.unmerged {
				t.Errorf("unmerged files = %q, want %q", got, tt.unmerged)
			}
			if got := local.Git(t, "stash", "list", "--format=%s"); strings.Contains(got, "\n") || !strings.HasSuffix(got, ": autostash") {
				t.Errorf("stash list = %q, want one autostash entry", got)
			}
			if got := local.Git(t, "show", "stash@{0}:tracked.txt"); got != "local edit" {
				t.Errorf("stashed tracked.txt = %q, want %q", got, "local edit")
			}
			head := fmt.Sprintf("Updated branch main (was %s).\n  ", oldSHA[:7])
			if !strings.HasPrefix(out, head) {
				t.Errorf("output = %q, want prefix %q", out, head)
			}
			if !regexp.MustCompile(`(?m)^  .*` + tt.gitText).MatchString(out) {
				t.Errorf("output = %q, want indented Git autostash conflict text", out)
			}
		})
	}
}

func TestSync_AutostashCannotStore(t *testing.T) {
	local, peer, _ := worktreeSetup(t)
	pushCommit(t, peer, "main", "tracked.txt")
	local.Git(t, "pull", "--ff-only")

	writeFile(t, local.Dir, "tracked.txt", "local edit\n")
	newSHA := commitFile(t, peer, "tracked.txt", "upstream edit\n", "edit tracked file")
	peer.Push(t, "origin", "main")
	// Lock refs/stash to block the stash write.
	lock := filepath.Join(local.Git(t, "rev-parse", "--path-format=absolute", "--git-common-dir"), "refs", "stash.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("LC_ALL", "C")
	local.Chdir(t)
	out := mustSync(t, options{autostash: autostashOn})

	wantRef(t, local, "main", newSHA)
	m := regexp.MustCompile(`cannot store ([0-9a-f]+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("output = %q, want Git's cannot store error", out)
	}
	if got := local.Git(t, "show", m[1]+":tracked.txt"); got != "local edit" {
		t.Errorf("lost stash tracked.txt = %q, want %q", got, "local edit")
	}
}

func TestSync_UntrackedFileInOtherWorktreeDoesNotBlockFastForward(t *testing.T) {
	local, peer, work := worktreeSetup(t)
	newSHA := pushCommit(t, peer, "main", "f.txt")
	writeFile(t, local.Dir, "junk", "x\n")

	work.Chdir(t)
	mustSync(t, options{})

	wantRef(t, local, "main", newSHA)
	if got := local.Git(t, "status", "--porcelain"); got != "?? junk" {
		t.Errorf("primary status = %q, want only the untracked file", got)
	}
}

func TestSync_OtherWorktreeIsSkippedAndSyncContinues(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, local *gittest.Repo)
		want  string
	}{
		{"dirty", func(t *testing.T, local *gittest.Repo) {
			writeFile(t, local.Dir, "wip.txt", "wip\n")
			local.Git(t, "add", "wip.txt")
		}, " has local changes"},
		{"missing directory", func(t *testing.T, local *gittest.Repo) {
			// A missing worktree makes the status check fail.
			gone := filepath.Join(t.TempDir(), "gone")
			local.Git(t, "checkout", "--quiet", "--detach")
			local.Git(t, "worktree", "add", gone, "main")
			if err := os.RemoveAll(gone); err != nil {
				t.Fatal(err)
			}
		}, "warning: 'main' not updated: "},
		{"untracked file collides with incoming file", func(t *testing.T, local *gittest.Repo) {
			writeFile(t, local.Dir, "main more", "mine\n")
		}, "warning: 'main' not updated in "},
		{"checked out in several worktrees", func(t *testing.T, local *gittest.Repo) {
			addWorktree(t, local, "main")
		}, "warning: 'main' is checked out in several worktrees"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local, peer, work := worktreeSetup(t)
			oldMain := refSHA(t, local, "main")
			pushCommit(t, peer, "main", "main more")
			otherSHA := pushCommit(t, peer, "other-branch", "other more")
			tt.setup(t, local)
			status := local.Git(t, "status", "--porcelain")

			work.Chdir(t)
			out := mustSync(t, options{})

			wantOutput(t, out, tt.want)
			wantRef(t, local, "main", oldMain)
			wantRef(t, local, "other-branch", otherSHA)
			if got := local.Git(t, "status", "--porcelain"); got != status {
				t.Errorf("skipped worktree status = %q, want %q", got, status)
			}
		})
	}
}

func TestSync_MidRebaseWorktreeIsLeftAlone(t *testing.T) {
	local, peer, _ := worktreeSetup(t)
	pushCommit(t, peer, "other-branch", "f.txt")
	local.Git(t, "fetch", "origin")
	local.Git(t, "branch", "-f", "other-branch", "origin/other-branch")
	local.Commit(t, "main moves on")

	rb := &gittest.Repo{Dir: filepath.Join(t.TempDir(), "rb")}
	local.Git(t, "worktree", "add", rb.Dir, "other-branch")
	stopRebase(t, rb)
	oldOther := refSHA(t, local, "other-branch")
	pushCommit(t, peer, "other-branch", "g.txt")

	local.Chdir(t)
	out := mustSync(t, options{})

	wantOutput(t, out, "warning: 'other-branch' not updated: ")
	wantRef(t, local, "other-branch", oldOther)
	if got := rb.Git(t, "status", "--porcelain"); got != "" {
		t.Errorf("rebasing worktree status = %q, want clean", got)
	}
	if _, err := os.Stat(filepath.Join(rb.Dir, "g.txt")); err == nil {
		t.Error("g.txt appeared in the rebasing worktree")
	}
}

func TestSync_WorktreePathWithNewlineIsUpdated(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows paths cannot contain a newline")
	}
	local, peer, _ := worktreeSetup(t)
	wt := &gittest.Repo{Dir: filepath.Join(t.TempDir(), "a\nb")}
	local.Git(t, "worktree", "add", wt.Dir, "other-branch")
	newSHA := pushCommit(t, peer, "other-branch", "f.txt")

	local.Chdir(t)
	mustSync(t, options{})

	wantRef(t, local, "other-branch", newSHA)
	if got := wt.Git(t, "status", "--porcelain"); got != "" {
		t.Errorf("status = %q, want clean", got)
	}
}

func TestSync_PruneKeepsBranchHeldByWorktree(t *testing.T) {
	const heldWarning = "warning: 'feature' was deleted on origin, but is checked out in"
	tests := []struct {
		name  string
		setup func(t *testing.T, local, work *gittest.Repo) (from *gittest.Repo)
		want  string
	}{
		{"current in linked worktree with default branch held by primary", func(t *testing.T, _, work *gittest.Repo) *gittest.Repo {
			work.Checkout(t, "feature")
			return work
		}, "warning: 'feature' was deleted on origin, but 'main' is checked out in"},
		{"checked out in another worktree", func(t *testing.T, local, work *gittest.Repo) *gittest.Repo {
			local.Checkout(t, "feature")
			return work
		}, heldWarning},
		{"checked out in current and another worktree", func(t *testing.T, local, _ *gittest.Repo) *gittest.Repo {
			local.Checkout(t, "feature")
			addWorktree(t, local, "feature")
			return local
		}, heldWarning},
		{"mid-rebase in current worktree", func(t *testing.T, local, _ *gittest.Repo) *gittest.Repo {
			local.Checkout(t, "feature")
			local.Commit(t, "feature work")
			stopRebase(t, local)
			// Make feature eligible for pruning except for the paused rebase.
			local.Git(t, "push", "origin", "refs/heads/feature:refs/heads/main")
			return local
		}, heldWarning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local, peer, work := worktreeSetup(t)
			publish(t, peer, local, "feature")
			from := tt.setup(t, local, work)
			featureSHA := refSHA(t, local, "feature")
			peer.Push(t, "origin", "--delete", "feature")

			from.Chdir(t)
			out := mustSync(t, withPrune)

			wantOutput(t, out, tt.want)
			wantRef(t, local, "feature", featureSHA)
		})
	}
}

func TestProcessArgs(t *testing.T) {
	tests := map[string]struct {
		args       []string
		want       options
		wantStdout string
		wantErr    string
	}{
		"no args":             {want: options{autostash: autostashUnset}},
		"autostash":           {args: []string{"--autostash"}, want: options{autostash: autostashOn}},
		"no autostash":        {args: []string{"--no-autostash"}, want: options{autostash: autostashOff}},
		"last flag disables":  {args: []string{"--autostash", "--no-autostash"}, want: options{autostash: autostashOff}},
		"last flag enables":   {args: []string{"--no-autostash", "--autostash"}, want: options{autostash: autostashOn}},
		"prune":               {args: []string{"--prune"}, want: options{prune: true}},
		"autostash and prune": {args: []string{"--autostash", "--prune"}, want: options{autostash: autostashOn, prune: true}},
		"flag before --":      {args: []string{"--autostash", "--"}, want: options{autostash: autostashOn}},
		"flag after --":       {args: []string{"--", "--autostash"}, wantErr: `too many arguments: "--autostash"`},
		"help":                {args: []string{"-h"}, want: options{done: true}, wantStdout: usage + "\n"},
		"long help":           {args: []string{"--help"}, want: options{done: true}, wantStdout: usage + "\n"},
		"version":             {args: []string{"--version"}, want: options{done: true}, wantStdout: "git-sync dev\n"},
		"short version":       {args: []string{"-v"}, want: options{done: true}, wantStdout: "git-sync dev\n"},
		"help wins":           {args: []string{"--bogus", "--autostash", "-h", "-v"}, want: options{done: true}, wantStdout: usage + "\n"},
		"help after --":       {args: []string{"--", "-h"}, wantErr: `too many arguments: "-h"`},
		"unknown long":        {args: []string{"--bogus"}, wantErr: `unknown option "--bogus"`},
		"unknown short":       {args: []string{"-x"}, wantErr: `unknown option "-x"`},
		"-- alone":            {args: []string{"--"}},
		"too many arguments":  {args: []string{"origin"}, wantErr: `too many arguments: "origin"`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			opts, err := processArgs(tt.args, &out)
			if opts != tt.want {
				t.Errorf("options = %+v, want %+v", opts, tt.want)
			}
			if out.String() != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", out.String(), tt.wantStdout)
			}
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("error = %v, want containing %q", err, tt.wantErr)
			case tt.wantErr != "" && !strings.Contains(err.Error(), usage):
				t.Errorf("error missing usage text: %v", err)
			}
		})
	}
}

func TestSync_HashesFollowCoreAbbrev(t *testing.T) {
	local, peer := newRepos(t)
	publish(t, peer, local, "feature")
	oldMain := refSHA(t, local, "main")
	featureSHA := refSHA(t, local, "feature")
	peer.Push(t, "origin", "--delete", "feature")
	newMain := pushCommit(t, peer, "main", "main more")
	local.Git(t, "config", "core.abbrev", "12")

	local.Chdir(t)
	out := mustSync(t, withPrune)

	wantOutput(t, out, "Updated branch main (was "+oldMain[:12]+")")
	wantOutput(t, out, "Deleted branch feature (was "+featureSHA[:12]+")")
	wantRef(t, local, "main", newMain)
	wantRef(t, local, "feature", "")
}

func TestShortSHA_Fallback(t *testing.T) {
	gittest.NewBare(t).Clone(t).Chdir(t)

	if got := shortSHA("0123456789abcdef"); got != "0123456" {
		t.Errorf("shortSHA = %q, want fallback 0123456", got)
	}
}
