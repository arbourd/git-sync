package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestShellCompletion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell completions are not supported on Windows")
	}
	cases := []struct {
		line, want, reject string
	}{
		{line: "git-sync --", want: "--autostash --no-autostash --prune --help --version"},
		{line: "git -C nested sync --p", want: "--prune"},
		{line: "git-sync --autostash --no", want: "--no-autostash"},
		{line: "git-sync -- --p", reject: "--prune"},
		{line: "git-sync --prune=completion-p", reject: "--prune --prune=completion-probe.txt completion-probe.txt"},
		{line: "git-sync completion-p", reject: "completion-probe.txt"},
	}
	source, dir := completionEnv(t)

	for _, shell := range []string{"bash", "fish", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			if _, err := exec.LookPath(shell); err != nil {
				t.Fatalf("completion tests require %s: %v", shell, err)
			}
			if shell == "bash" {
				cmd := exec.CommandContext(t.Context(), shell, "--noprofile", "--norc", "-c", "(( BASH_VERSINFO[0] >= 4 ))")
				cmd.Env = append(cmd.Environ(), "BASH_ENV=")
				if err := cmd.Run(); err != nil {
					t.Fatalf("completion tests require Bash 4 or later: %v", err)
				}
			}
			for _, tc := range cases {
				t.Run(tc.line, func(t *testing.T) {
					got := shellCompletion(t, shell, source, dir, tc.line)
					for want := range strings.FieldsSeq(tc.want) {
						if !got[want] {
							t.Errorf("missing %q in %v", want, got)
						}
					}
					for reject := range strings.FieldsSeq(tc.reject) {
						if got[reject] {
							t.Errorf("unexpected %q in %v", reject, got)
						}
					}
				})
			}
		})
	}
}

func completionEnv(t *testing.T) (string, string) {
	t.Helper()
	source, err := filepath.Abs("completions")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "completion-probe.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zsh-setup"), []byte(zshCompletionSetup), 0600); err != nil {
		t.Fatal(err)
	}

	// Fish requires the command on PATH to load its completion script.
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "git-sync")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build git-sync: %v\n%s", err, out)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return source, dir
}

func shellCompletion(t *testing.T, shell, source, dir, line string) map[string]bool {
	t.Helper()
	out := shellCompletionOutput(t, shell, source, dir, line)
	matches := make(map[string]bool)
	for line := range strings.Lines(out) {
		candidate, _, _ := strings.Cut(strings.TrimSpace(line), "\t")
		candidate = strings.Trim(candidate, "'\"")
		candidate = strings.TrimPrefix(candidate, "./")
		if candidate == "" {
			continue
		}
		if matches[candidate] {
			t.Errorf("duplicate completion %q", candidate)
		}
		matches[candidate] = true
	}
	return matches
}

func shellCompletionOutput(t *testing.T, shell, source, dir, line string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var args []string
	switch shell {
	case "bash":
		args = []string{"--noprofile", "--norc", "-c", bashCompletion}
	case "fish":
		args = []string{"--no-config", "-c", fishCompletion}
	case "zsh":
		args = []string{"-dfc", zshCompletion}
	default:
		t.Fatalf("unsupported shell %q", shell)
	}
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(),
		"HOME="+dir, "XDG_CONFIG_HOME="+dir, "XDG_CACHE_HOME="+dir, "XDG_DATA_HOME="+dir,
		"ZDOTDIR="+dir, "BASH_ENV=", "TERM=dumb",
		"COMPLETION_DIRECTORY="+source,
		"COMPLETION_SCRIPT="+filepath.Join(source, "git-sync."+shell),
		"COMPLETION_SETUP="+filepath.Join(dir, "zsh-setup"),
		"COMPLETION_OUTPUT="+filepath.Join(t.TempDir(), "completion-output"),
		"COMPLETION_LINE="+line,
	)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			t.Fatalf("%s: %v", shell, ctx.Err())
		}
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			t.Fatalf("%s: %v\n%s\n%s", shell, err, out, exit.Stderr)
		}
		t.Fatalf("%s: %v", shell, err)
	}
	return string(out)
}

// Bash provides completion state only in an interactive Readline callback.
const bashCompletion = `source "$COMPLETION_SCRIPT" || exit
read -r -a COMP_WORDS <<< "$COMPLETION_LINE"
if [[ $COMPLETION_LINE == *" " ]]; then COMP_WORDS+=(""); fi
COMP_CWORD=$((${#COMP_WORDS[@]} - 1))
if [[ ${COMP_WORDS[0]} == git ]]; then
    words=("${COMP_WORDS[@]}")
    cword=$COMP_CWORD
    __git_cmd_idx=1
    if [[ ${words[1]} == -C ]]; then
        __git_cmd_idx=3
        __git_C_args=("-C" "${words[2]}")
    fi
else
    complete -p "${COMP_WORDS[0]}" >/dev/null || exit
fi
_git_sync
printf '%s\n' "${COMPREPLY[@]}"`

const ptyCompletion = `for marker in __completion_ready__ __completion_done__; do
    for (( attempt=0; attempt<250; attempt++ )); do
        if [[ -f $COMPLETION_OUTPUT && $(< "$COMPLETION_OUTPUT") == *$marker* ]]; then
            break
        fi
        while zpty -r completion ignored; do :; done
        sleep .02
    done
    if (( attempt == 250 )); then
        print -u2 -- "Timed out waiting for $marker"
        exit 1
    fi
    if [[ $marker == __completion_ready__ ]]; then
        zpty -w -n completion "$completion_input"
    fi
done
while IFS= read -r candidate; do
    [[ $candidate == __completion_* ]] || print -r -- "$candidate"
done < "$COMPLETION_OUTPUT"`

const fishCompletion = `set -p fish_complete_path "$COMPLETION_DIRECTORY"
complete --do-complete "$COMPLETION_LINE"`

const zshCompletion = `zmodload zsh/zpty
zpty -b completion zsh -df
zpty -w completion 'source "$COMPLETION_SETUP"'
completion_input=$'\x18'
` + ptyCompletion

const zshCompletionSetup = `
autoload -Uz compinit
# Ignore insecure completion paths so compinit cannot prompt in CI.
compinit -D -i
source "$COMPLETION_SCRIPT"
compadd() {
    local -a matches
    if (( ${argv[(I)-[AOD]]} )); then
        builtin compadd "$@"
    else
        builtin compadd -A matches "$@"
        if (( ${#matches} )); then
            print -rl -- "${matches[@]}" >> "$COMPLETION_OUTPUT"
        fi
        builtin compadd "$@"
    fi
}
completion_probe() {
    BUFFER=$COMPLETION_LINE
    CURSOR=${#BUFFER}
    zle list-choices
    print -r -- __completion_done__ >> "$COMPLETION_OUTPUT"
    BUFFER=
}
zle -N completion_probe
bindkey "^X" completion_probe
print -r -- __completion_ready__ >> "$COMPLETION_OUTPUT"
`
