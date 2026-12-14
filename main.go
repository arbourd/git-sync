package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/arbourd/git-sync/internal/gitw"
)

const (
	green      = "\033[32m"
	lightGreen = "\033[32;1m"
	red        = "\033[31m"
	lightRed   = "\033[31;1m"
	resetColor = "\033[0m"
)

// Version is set via -ldflags at build time.
var Version = "dev"

const usage = `Usage: git-sync [options]

Update eligible local branches from their remotes.

Options:
      --[no-]autostash  Temporarily stash tracked changes in the current worktree
      --prune           Delete merged branches whose upstream is gone
  -h, --help            Show this help message
  -v, --version         Show version`

func main() {
	opts, err := processArgs(os.Args[1:], os.Stdout)
	if err == nil && !opts.done {
		err = sync(opts)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %s\n", formatError(err))
		os.Exit(1)
	}
}

type autostashMode uint8

const (
	autostashUnset autostashMode = iota
	autostashOn
	autostashOff
)

// options are the parsed command line. done means help or the version was
// printed and there is nothing left to do.
type options struct {
	autostash autostashMode
	prune     bool
	done      bool
}

// processArgs parses args, printing help or the version to stdout if asked.
// Help and version win wherever they appear before "--".
func processArgs(args []string, stdout io.Writer) (opts options, err error) {
	for _, a := range args {
		if a == "--" {
			break
		}
		switch a {
		case "-h", "--help":
			_, err = fmt.Fprintln(stdout, usage)
			return options{done: true}, err
		case "-v", "--version":
			_, err = fmt.Fprintf(stdout, "git-sync %s\n", Version)
			return options{done: true}, err
		}
	}

	// No positional arguments.
	for i, a := range args {
		switch {
		case a == "--prune":
			opts.prune = true
		case a == "--autostash":
			opts.autostash = autostashOn
		case a == "--no-autostash":
			opts.autostash = autostashOff
		case a == "--":
			if i+1 < len(args) {
				return options{}, fmt.Errorf("too many arguments: %q\n\n%s", args[i+1], usage)
			}
			return opts, nil
		case strings.HasPrefix(a, "-"):
			return options{}, fmt.Errorf("unknown option %q\n\n%s", a, usage)
		default:
			return options{}, fmt.Errorf("too many arguments: %q\n\n%s", a, usage)
		}
	}
	return opts, nil
}

func (o options) autostashEnabled() (bool, error) {
	if o.autostash == autostashUnset {
		return gitw.MergeAutoStash()
	}
	return o.autostash == autostashOn, nil
}

// formatError trims err and strips a leading "fatal: ".
func formatError(err error) string {
	return strings.TrimPrefix(strings.TrimSpace(err.Error()), "fatal: ")
}

// syncer holds state shared across branches.
type syncer struct {
	remote        string
	defaultBranch string
	currentBranch string
	dir           string              // root of the current worktree
	worktrees     map[string][]string // branch -> paths of the worktrees holding it
	autostash     bool
}

func warnf(format string, a ...any) { fmt.Printf("warning: "+format+"\n", a...) }

func sync(opts options) error {
	if !gitw.IsGitDir() {
		return errors.New("not a git repository")
	}

	autostash, err := opts.autostashEnabled()
	if err != nil {
		return err
	}

	remotes, err := gitw.Remotes()
	if err != nil {
		return err
	}

	tracking, err := gitw.BranchesWithRemotes()
	if err != nil {
		return err
	}

	remote, defaultBranch, err := mainRemote(remotes, tracking)
	if err != nil {
		return err
	}

	dir, _ := gitw.Toplevel() // empty in a bare repo, where no worktree is current

	worktrees, err := gitw.Worktrees()
	if err != nil {
		return err
	}

	s := &syncer{
		remote:        remote,
		defaultBranch: defaultBranch,
		currentBranch: gitw.CurrentBranch(),
		dir:           dir,
		worktrees:     worktrees,
		autostash:     autostash,
	}

	if err := gitw.Fetch(remote); err != nil {
		return err
	}

	branches, err := gitw.LocalBranches()
	if err != nil {
		return err
	}

	needed := make(map[string]bool)
	for _, branch := range branches {
		if r := tracking[branch.Name]; r != "" {
			needed[r] = true
		}
	}
	fetched := map[string]bool{remote: true}
	for _, name := range remotes {
		if name == remote || !needed[name] {
			continue
		}
		if err := gitw.Fetch(name); err != nil {
			warnf("could not fetch %s: %s", name, formatError(err))
			continue
		}
		fetched[name] = true
	}

	for _, branch := range branches {
		name := branch.Name
		branchRemote := tracking[name]
		switch {
		case branchRemote == "":
			candidate := fmt.Sprintf("refs/remotes/%s/%s", remote, name)
			if gitw.HasFile(candidate) {
				err = s.update(name, candidate)
			}
		case !fetched[branchRemote] || branch.Upstream == "":
			continue
		case gitw.HasFile(branch.Upstream):
			err = s.update(name, branch.Upstream)
		case opts.prune:
			err = s.prune(name, branchRemote)
		default:
			warnf("'%s' was deleted on %s", name, branchRemote)
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// mainRemote prefers a remote tracked by its local default branch.
func mainRemote(remotes []string, tracking map[string]string) (string, string, error) {
	var remote, defaultBranch string
	var fallbackRemote, fallbackBranch string
	headCount := 0
	for _, name := range remotes {
		branch, err := gitw.DefaultBranch(name)
		if err != nil || !gitw.HasFile("refs/remotes", name, "HEAD") {
			continue
		}
		headCount++
		fallbackRemote, fallbackBranch = name, branch
		if tracking[branch] != name {
			continue
		}
		if remote != "" {
			return "", "", errors.New("multiple remotes are tracked by their default branches")
		}
		remote, defaultBranch = name, branch
	}
	if remote != "" {
		return remote, defaultBranch, nil
	}
	if headCount == 1 {
		return fallbackRemote, fallbackBranch, nil
	}
	return "", "", errors.New("could not find a remote with a HEAD ref that matches default branch tracking")
}

// update fast-forwards branch to upstream, or warns if it has local commits.
func (s *syncer) update(branch, upstream string) error {
	ref := localRef(branch)
	diff, err := gitw.NewRange(ref, upstream)
	if err != nil {
		return err
	}

	switch {
	case diff.IsIdentical():
		return nil
	case !diff.IsAncestor():
		warnf("'%s' seems to contain unpushed commits", branch)
		return nil
	}

	// A checked out branch must move inside its worktree, or that worktree's index and files go stale.
	// Several worktrees can hold one only through `worktree add --force`, so leave it alone.
	dirs := s.worktrees[branch]
	switch len(dirs) {
	case 0:
		if err := gitw.UpdateRef(ref, upstream); err != nil {
			return err
		}
		printUpdated(branch, diff.A)
	case 1:
		s.updateIn(dirs[0], branch, upstream, diff.A)
	default:
		warnf("'%s' is checked out in several worktrees (%s), not updated", branch, strings.Join(dirs, ", "))
	}
	return nil
}

func (s *syncer) updateIn(dir, branch, upstream, was string) {
	autostash := s.autostash && dir == s.dir
	if gitw.InProgress(dir) {
		warnf("'%s' not updated: %s has an operation in progress", branch, dir)
		return
	}
	if !autostash && !gitw.IsClean(dir) {
		warnf("'%s' not updated: %s has local changes", branch, dir)
		return
	}

	out, err := gitw.FastForwardIn(dir, upstream, autostash)
	if err != nil {
		warnf("'%s' not updated in %s: %s", branch, dir, formatError(err))
		return
	}
	printUpdated(branch, was)
	if out != "" {
		fmt.Println("  " + strings.ReplaceAll(out, "\n", "\n  "))
	}
}

func printUpdated(branch, was string) {
	fmt.Printf("%sUpdated branch %s%s%s (was %s).\n", green, lightGreen, branch, resetColor, shortSHA(was))
}

// elsewhere returns a worktree holding branch, ignoring the current one if branch is checked out there.
func (s *syncer) elsewhere(branch string) (dir string, ok bool) {
	for _, d := range s.worktrees[branch] {
		if branch != s.currentBranch || d != s.dir {
			return d, true
		}
	}
	return "", false
}

func (s *syncer) switched(from, to string) {
	s.currentBranch = to
	if s.dir != "" {
		s.worktrees[to] = []string{s.dir}
	}
	delete(s.worktrees, from)
}

// prune deletes branch if it is merged (including rebased or squashed) into the default branch.
func (s *syncer) prune(branch, remote string) error {
	defaultRef := fmt.Sprintf("refs/remotes/%s/%s", s.remote, s.defaultBranch)
	diff, err := gitw.NewRange(localRef(branch), defaultRef)
	if err != nil {
		return err
	}

	if !diff.IsAncestor() && !gitw.IsApplied(localRef(branch), defaultRef) {
		warnf("'%s' was deleted on %s, but appears not merged into '%s'", branch, remote, s.defaultBranch)
		return nil
	}

	if dir, ok := s.elsewhere(branch); ok {
		warnf("'%s' was deleted on %s, but is checked out in %s, not deleted", branch, remote, dir)
		return nil
	}

	// Can't delete the checked out branch.
	if branch == s.currentBranch {
		if dir, ok := s.elsewhere(s.defaultBranch); ok {
			warnf("'%s' was deleted on %s, but '%s' is checked out in %s, not deleted", branch, remote, s.defaultBranch, dir)
			return nil
		}
		if err := gitw.Checkout(s.defaultBranch); err != nil {
			return err
		}
		s.switched(branch, s.defaultBranch)
	}

	if err := gitw.DeleteBranch(branch); err != nil {
		return err
	}

	fmt.Printf("%sDeleted branch %s%s%s (was %s).\n", red, lightRed, branch, resetColor, shortSHA(diff.A))
	return nil
}

func localRef(branch string) string {
	return "refs/heads/" + branch
}

// shortSHA abbreviates rev with git, falling back to its first 7 characters.
func shortSHA(rev string) string {
	if short, err := gitw.ShortSHA(rev); err == nil {
		return short
	}
	if len(rev) <= 7 {
		return rev
	}
	return rev[:7]
}
