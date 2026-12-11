// Package gittest builds disposable, isolated git repositories for tests.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Repo is a real, disposable git repository used for tests.
type Repo struct {
	Dir string
}

// NewBare creates a bare repository with a single initial commit on "main".
func NewBare(t testing.TB) *Repo {
	t.Helper()
	isolate(t)

	dir := t.TempDir()
	runIn(t, dir, "init", "--bare", "-b", "main")

	// Bare repos can't be committed into directly, so seed via a throwaway clone.
	seed := t.TempDir()
	runIn(t, seed, "init", "-b", "main")
	runIn(t, seed, "commit", "--allow-empty", "-m", "initial commit")
	runIn(t, seed, "push", dir, "main")

	return &Repo{Dir: dir}
}

// NewSHA256 creates a non-bare SHA-256 repository with one initial commit on "main".
func NewSHA256(t testing.TB) *Repo {
	t.Helper()
	isolate(t)

	dir := t.TempDir()
	runIn(t, dir, "init", "--object-format=sha256", "-b", "main")
	runIn(t, dir, "commit", "--allow-empty", "-m", "initial commit")

	return &Repo{Dir: dir}
}

// Clone clones r into a fresh temp directory, tracked as "origin".
func (r *Repo) Clone(t testing.TB) *Repo {
	t.Helper()
	isolate(t)

	dir := t.TempDir()
	runIn(t, dir, "clone", r.Dir, ".")

	return &Repo{Dir: dir}
}

// Commit commits a new file named msg with msg as its message and returns the full SHA.
func (r *Repo) Commit(t testing.TB, msg string) string {
	t.Helper()
	// Real content, so branches differ in tree and not only in history.
	if err := os.WriteFile(filepath.Join(r.Dir, msg), []byte(msg), 0o644); err != nil {
		t.Fatalf("gittest: %v", err)
	}
	runIn(t, r.Dir, "add", "--", msg)
	runIn(t, r.Dir, "commit", "-m", msg)
	return strings.TrimSpace(runIn(t, r.Dir, "rev-parse", "HEAD"))
}

// CreateBranch creates a new branch at HEAD without switching to it.
func (r *Repo) CreateBranch(t testing.TB, name string) {
	t.Helper()
	runIn(t, r.Dir, "branch", name)
}

// Checkout switches the working tree to the given branch.
func (r *Repo) Checkout(t testing.TB, name string) {
	t.Helper()
	runIn(t, r.Dir, "checkout", "--quiet", name)
}

// Push runs `git push` with the given args in r.
func (r *Repo) Push(t testing.TB, args ...string) {
	t.Helper()
	runIn(t, r.Dir, append([]string{"push"}, args...)...)
}

// Git runs an arbitrary git command in r and returns trimmed stdout.
func (r *Repo) Git(t testing.TB, args ...string) string {
	t.Helper()
	return strings.TrimSpace(runIn(t, r.Dir, args...))
}

// Chdir makes r.Dir the process's cwd for the rest of the test.
func (r *Repo) Chdir(t testing.TB) {
	t.Helper()
	t.Chdir(r.Dir)
}

// isolate pins git's environment to per-test temp locations.
func isolate(t testing.TB) {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "git-sync tests")
	t.Setenv("GIT_AUTHOR_EMAIL", "git-sync-tests@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "git-sync tests")
	t.Setenv("GIT_COMMITTER_EMAIL", "git-sync-tests@example.com")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	// Keep the host's repo and config out of the tests, e.g. when run from a git hook.
	// The ceiling is this test's temp root, which holds every t.TempDir of the test, so
	// discovery from any of them stops there. A test that never calls isolate gets no ceiling.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(home))
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR"} {
		// Setenv first so the original value is restored when the test ends.
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatalf("gittest: %v", err)
		}
	}
}

func runIn(t testing.TB, dir string, args ...string) string {
	t.Helper()

	var stdout, stderr strings.Builder
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		output := stdout.String() + stderr.String()
		t.Fatalf("gittest: git %s (in %s): %v\n%s", strings.Join(args, " "), dir, err, output)
	}
	return stdout.String()
}
