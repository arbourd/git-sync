package gitw_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/arbourd/git-sync/internal/gittest"
	"github.com/arbourd/git-sync/internal/gitw"
)

func TestRemotes(t *testing.T) {
	remote := gittest.NewBare(t)
	local := remote.Clone(t)
	local.Git(t, "remote", "add", "team/fork", remote.Dir)
	local.Chdir(t)

	got, err := gitw.Remotes()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"origin", "team/fork"}) {
		t.Errorf("Remotes() = %q, want origin and team/fork", got)
	}
}

func TestLocalBranches(t *testing.T) {
	local := gittest.NewBare(t).Clone(t)
	local.Git(t, "branch", "--track", "feature", "origin/main")
	local.CreateBranch(t, "solo")
	local.Git(t, "update-ref", "-d", "refs/remotes/origin/main")
	local.Chdir(t)

	got, err := gitw.LocalBranches()
	if err != nil {
		t.Fatal(err)
	}
	want := []gitw.LocalBranch{
		{Name: "feature", Upstream: "refs/remotes/origin/main"},
		{Name: "main", Upstream: "refs/remotes/origin/main"},
		{Name: "solo"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("LocalBranches() = %+v, want %+v", got, want)
	}
}

func TestFastForwardIn_AutostashDisabledOverridesConfig(t *testing.T) {
	remote := gittest.NewBare(t)
	peer := remote.Clone(t)
	const file = "tracked"
	base := peer.Commit(t, file)
	peer.Push(t, "origin", "main")
	local := remote.Clone(t)

	if err := os.WriteFile(filepath.Join(peer.Dir, file), []byte("upstream edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	peer.Git(t, "commit", "-am", "upstream edit")
	peer.Push(t, "origin", "main")
	local.Git(t, "fetch", "origin")

	path := filepath.Join(local.Dir, file)
	const edit = "local edit\n"
	if err := os.WriteFile(path, []byte(edit), 0o644); err != nil {
		t.Fatal(err)
	}
	local.Git(t, "config", "merge.autoStash", "true")

	if out, err := gitw.FastForwardIn(local.Dir, "refs/remotes/origin/main", false); out != "" || err == nil {
		t.Fatalf("FastForwardIn() = %q, %v, want empty output and a merge error", out, err)
	}
	if got := local.Git(t, "rev-parse", "HEAD"); got != base {
		t.Errorf("HEAD = %q, want unchanged %q", got, base)
	}
	if got := local.Git(t, "stash", "list"); got != "" {
		t.Errorf("stash = %q, want empty", got)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != edit {
		t.Errorf("tracked file = %q, %v, want %q", got, err, edit)
	}
}

func TestMergeAutoStash(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value string
		want  bool
	}{
		{name: "true", value: "yes", want: true},
		{name: "false", value: "false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local := gittest.NewBare(t).Clone(t)
			local.Git(t, "config", "merge.autoStash", tt.value)
			local.Chdir(t)
			got, err := gitw.MergeAutoStash()
			if err != nil || got != tt.want {
				t.Fatalf("MergeAutoStash() = %t, %v, want %t, nil", got, err, tt.want)
			}
		})
	}
}

func TestWorktrees_MidRebase(t *testing.T) {
	for _, backend := range []string{"--merge", "--apply"} {
		t.Run(backend, func(t *testing.T) {
			remote := gittest.NewBare(t)
			local := remote.Clone(t)
			local.Chdir(t)

			// Conflicting edits stop the rebase, leaving a detached HEAD and the backend's head-name file.
			conflict := filepath.Join(local.Dir, "conflict")
			edit := func(content string) {
				if err := os.WriteFile(conflict, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
				local.Git(t, "add", "conflict")
				local.Git(t, "commit", "-m", content)
			}
			local.CreateBranch(t, "feature")
			local.Checkout(t, "feature")
			edit("feature")
			local.Checkout(t, "main")
			edit("main")
			local.Checkout(t, "feature")

			rebase := exec.CommandContext(t.Context(), "git", "rebase", backend, "main")
			rebase.Dir = local.Dir
			if err := rebase.Run(); err == nil {
				t.Fatal("rebase succeeded, want a conflict")
			}

			got, err := gitw.Worktrees()
			if err != nil {
				t.Fatalf("Worktrees() error: %v", err)
			}
			if len(got["feature"]) != 1 || !samePath(got["feature"][0], local.Dir) {
				t.Fatalf("Worktrees()[feature] = %q, want [%q]", got["feature"], local.Dir)
			}
			if !gitw.InProgress(local.Dir) {
				t.Error("InProgress() = false mid-rebase, want true")
			}
		})
	}
}

func samePath(a, b string) bool {
	a, _ = filepath.EvalSymlinks(a)
	b, _ = filepath.EvalSymlinks(b)
	return a == b
}

func TestIsClean(t *testing.T) {
	remote := gittest.NewBare(t)
	local := remote.Clone(t)

	if !gitw.IsClean(local.Dir) {
		t.Error("IsClean() = false for a fresh clone, want true")
	}

	if err := os.WriteFile(filepath.Join(local.Dir, "junk"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !gitw.IsClean(local.Dir) {
		t.Error("IsClean() = false with only an untracked file, want true")
	}

	local.Git(t, "add", "junk")
	if gitw.IsClean(local.Dir) {
		t.Error("IsClean() = true with a staged file, want false")
	}

	if gitw.IsClean(filepath.Join(local.Dir, "missing")) {
		t.Error("IsClean() = true for a missing directory, want false")
	}
}

func TestDeleteBranch_Unmerged(t *testing.T) {
	remote := gittest.NewBare(t)
	local := remote.Clone(t)
	local.Chdir(t)

	local.CreateBranch(t, "feature")
	local.Checkout(t, "feature")
	local.Commit(t, "unmerged work")
	local.Checkout(t, "main")

	if err := gitw.DeleteBranch("feature"); err != nil {
		t.Fatalf("DeleteBranch() error: %v", err)
	}
	if got := local.Git(t, "for-each-ref", "refs/heads/feature"); got != "" {
		t.Fatalf("refs/heads/feature still exists: %q", got)
	}
}

func TestWorktrees_MidBisect(t *testing.T) {
	remote := gittest.NewBare(t)
	local := remote.Clone(t)
	local.Chdir(t)

	local.CreateBranch(t, "feature")
	local.Checkout(t, "feature")
	for _, msg := range []string{"one", "two", "three"} {
		local.Commit(t, msg)
	}
	local.Git(t, "bisect", "start", "HEAD", "HEAD~3")
	if got := local.Git(t, "rev-parse", "--abbrev-ref", "HEAD"); got != "HEAD" {
		t.Fatalf("HEAD = %q, want detached by the bisect", got)
	}

	got, err := gitw.Worktrees()
	if err != nil {
		t.Fatalf("Worktrees() error: %v", err)
	}
	if len(got["feature"]) != 1 || !samePath(got["feature"][0], local.Dir) {
		t.Fatalf("Worktrees()[feature] = %q, want [%q]", got["feature"], local.Dir)
	}
	if !gitw.InProgress(local.Dir) {
		t.Error("InProgress() = false mid-bisect, want true")
	}
}

func TestInProgress(t *testing.T) {
	for _, name := range []string{"rebase-merge", "rebase-apply", "BISECT_LOG", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer"} {
		t.Run(name, func(t *testing.T) {
			remote := gittest.NewBare(t)
			local := remote.Clone(t)

			if gitw.InProgress(local.Dir) {
				t.Fatal("InProgress() = true before the operation started, want false")
			}
			// Git keeps these three as directories; the rest are plain files.
			marker := filepath.Join(local.Dir, ".git", name)
			switch name {
			case "rebase-merge", "rebase-apply", "sequencer":
				if err := os.Mkdir(marker, 0o755); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.WriteFile(marker, []byte("x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if !gitw.InProgress(local.Dir) {
				t.Errorf("InProgress() = false with %s present, want true", name)
			}
		})
	}
}

func TestIsApplied_SHA256(t *testing.T) {
	repo := gittest.NewSHA256(t)
	repo.Git(t, "checkout", "-b", "feature")
	repo.Commit(t, "work")
	repo.Checkout(t, "main")
	repo.Git(t, "merge", "--squash", "feature")
	repo.Git(t, "commit", "-m", "squashed work")
	repo.Chdir(t)

	if !gitw.IsApplied("feature", "main") {
		t.Error("IsApplied = false, want true for work already on main in a SHA-256 repo")
	}

	repo.Checkout(t, "feature")
	repo.Commit(t, "unmerged")
	if gitw.IsApplied("feature", "main") {
		t.Error("IsApplied = true, want false for a branch with unmerged work")
	}
}
