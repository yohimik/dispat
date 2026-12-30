package harness

// A stand-in `git` on PATH, for the Git failures a black-box run cannot reach
// any other way.
//
// Some of what dispat does with Git has no fixture. `write-tree` failing, or
// `commit-tree` refusing, is a broken object store rather than a state a test
// can assemble; and what those arms promise is behaviour all the same — a
// package refused before it publishes, a diagnostic instead of a fatal — so
// the invocation is made to fail instead of the repository being broken.
//
// The stand-in is a POSIX shell script named `git`, in a directory put first
// on the PATH of the process under test and of nothing else. Every invocation
// it is not asked about is exec'd through to the real Git, so a run behaves
// exactly as it always did up to the one call the scenario is about, and the
// fixture's own `Repo.Git` calls never go near it: they resolve `git` from the
// test process's own PATH.
//
// dispat runs Git as `git -C <dir> [-c user.name=… -c user.email=…] <verb> …`,
// so the joined arguments carry both the repository and the subcommand and one
// shell glob selects either: `*commit-tree*` is a verb, `*-C */.links/sdk *`
// is a repository. Where one glob matches more invocations than a scenario
// means, the ordinal narrows it further.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// GitFaultMarker is what the stand-in writes to standard error on the
// invocation it fails. It is the suite's own wording rather than Git's, which
// is the point: no assertion in this suite may depend on how Git or the
// operating system phrases a failure.
const GitFaultMarker = "dispat integration git fault"
const gitFaultHeldPIDFile = "held-pid"

// GitFault is one Git failure injected into the dispat process under test: a
// glob over the arguments, which of the matching invocations it applies to,
// and what the stand-in answers them with.
//
// The zero ordinal fails every match. A positive Nth fails only that match,
// and with Onward it fails that match and every one after it — which is the
// difference between "the settlement's first `update-index` fails" and "this
// repository's Git is broken from here on".
type GitFault struct {
	// Pattern is a shell glob matched against the joined arguments of each
	// invocation, as `case "$*" in <Pattern>)`. An empty pattern matches
	// nothing, so a fault must always say what it is about.
	Pattern string
	// FirstInputLine narrows a matched command to one exact first stdin line,
	// such as the immutable output blob requested from cat-file --batch. A
	// different request is passed through unchanged and is not counted.
	FirstInputLine string
	// Code is the exit status a failed invocation reports. Zero selects 1,
	// which is what `git config` answers for a key that is absent; 128 is what
	// it answers for a file it cannot read, and the two are told apart by the
	// code under test, so a scenario says which one it means.
	Code int
	// Nth is the one-based ordinal of the match this fault applies to. Zero
	// applies it to every match.
	Nth int
	// Onward extends a positive Nth to every later match as well.
	Onward bool
	// Through ends an Onward range at this ordinal, inclusive: the matches
	// from Nth to Through fail and every one after them is the real Git's
	// again. It is how a scenario models a remote that fails for a while and
	// then recovers. Zero leaves the range open.
	Through int
	// Output is what the stand-in writes on standard output in place of
	// running Git at all. A fault with an Output succeeds — it is how a
	// scenario hands the code under test a reply it cannot parse, or a
	// revision that is not the one on disk — so Code says nothing about it.
	//
	// With After it is the reply in place of the real one rather than in place
	// of the command: the write applies and the caller is handed this answer
	// about it, which is the only way to model the reply a remote gives for a
	// write it has already accepted.
	Output string
	// After runs the real command before reporting failure. It models a lost
	// response after a successful remote write; the caller must read durable
	// state to distinguish it from a rejected write. With an Output the real
	// command's own standard output is discarded, so the caller reads the
	// crafted reply rather than both.
	After bool
	// ArmAfter is a second glob: while it is set, no invocation is counted or
	// failed until one matching ArmAfter has started. It is how a scenario
	// names "the first read after the build was offered" without counting the
	// reads before it, whose number depends on timing.
	ArmAfter string
	// WhileOutput selects a phase identified by event text already emitted by
	// the process itself. The first matching command after that event can be
	// faulted regardless of how many calls used the same arguments earlier.
	WhileOutput GitFaultOutputWindow
	// Hold stops a selected invocation before it runs, until the scenario
	// calls Resume, and then runs the real command. It models a remote that
	// is slow to answer, which is how a scenario puts an interrupt inside one
	// Git call: IsHeld says when the call is waiting. It takes precedence over
	// Code, Output and After.
	Hold bool

	t       testing.TB
	dir     string
	matches string
	realGit string
	// prefix names this fault's settings in the environment. A chained fault
	// has one of its own, so that the two stand-ins read two sets.
	prefix string
	// next is the fault a chain hands every invocation this one passes on,
	// in place of the real Git.
	next *GitFault
}

// GitFaultOutputWindow opens when File contains Marker and closes when
// EndFile is created. File must be written directly by the process under test.
type GitFaultOutputWindow struct {
	File    string
	Marker  string
	EndFile string
}

// gitFaultPrefix is the environment prefix of a fault that is not chained
// behind another one.
const gitFaultPrefix = "DISPAT_IT_GIT_FAULT_"

// NewGitFault writes the stand-in `git` into a fresh temporary directory and
// returns the fault, ready to be handed to a run through Env.
//
// The real Git is resolved here, once, to an absolute path: the stand-in has
// to reach it without consulting the PATH it is itself first on.
func NewGitFault(t testing.TB, fault GitFault) *GitFault {
	t.Helper()
	return newGitFault(t, fault, gitFaultPrefix)
}

// NewGitFaultChain puts two faults on one process. Every invocation meets the
// first stand-in, and whatever the first one runs, passing it through or
// running it before a lost answer, it hands to the second instead of to the
// real Git. It is how a scenario loses one answer and holds a later call in
// the same run. Env of the first fault is the environment of the chain.
func NewGitFaultChain(t testing.TB, first, second GitFault) (*GitFault, *GitFault) {
	t.Helper()
	head := newGitFault(t, first, gitFaultPrefix)
	head.next = newGitFault(t, second, "DISPAT_IT_GIT_FAULT2_")
	return head, head.next
}

func newGitFault(t testing.TB, fault GitFault, prefix string) *GitFault {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in git is a POSIX shell script")
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err, "git not available")
	fault.t, fault.realGit, fault.prefix = t, realGit, prefix
	fault.dir = t.TempDir()
	fault.matches = filepath.Join(fault.dir, "matches")
	require.NoError(t, os.MkdirAll(fault.matches, 0o755))
	// A chained stand-in reads its own set of settings: the script is the
	// same one with its variable names moved under the chain's prefix.
	script := gitFaultScript
	if prefix != gitFaultPrefix {
		script = strings.ReplaceAll(script, gitFaultPrefix, prefix)
		script = strings.ReplaceAll(script, "DISPAT_IT_GIT_REAL", prefix+"REAL")
	}
	require.NoError(t, os.WriteFile(filepath.Join(fault.dir, "git"), []byte(script), 0o755))
	return &fault
}

// Env is what one invocation needs to run against the stand-in: the PATH that
// finds it, the real Git it falls through to, and the fault's own settings.
//
// It is appended to whatever else the scenario passes — the file-protocol
// permission a fleet needs, above all — and exec keeps the last value of a
// repeated key, so this PATH wins over the inherited one.
func (f *GitFault) Env() []string {
	env := []string{"PATH=" + f.dir + string(os.PathListSeparator) + os.Getenv("PATH")}
	for fault := f; fault != nil; fault = fault.next {
		env = append(env, fault.settings()...)
		if fault.isNamingMessageWrite() {
			env = append(env, gitMessageWriteEnvironment())
		}
	}
	return env
}

// gitMessageWriteCommand is the Git command that stores a transport message
// where dispat leaves its store to Git.
const gitMessageWriteCommand = "unpack-objects"

// isNamingMessageWrite reports whether the fault waits for Git to store a
// transport message. A run stores its messages without a Git process, so such
// a fault would never meet one.
func (f *GitFault) isNamingMessageWrite() bool {
	return strings.Contains(f.Pattern, gitMessageWriteCommand) || strings.Contains(f.ArmAfter, gitMessageWriteCommand)
}

// gitMessageWriteEnvironment has the run store its messages with Git: it
// states core.looseCompression, one of the settings dispat leaves a store to
// Git for, at Git's own default, so nothing else about Git changes. The
// variable is the one Git hands its own `-c` options to a child in: Git reads
// it beside GIT_CONFIG_COUNT, so the settings a scenario or the machine counts
// there stay.
func gitMessageWriteEnvironment() string {
	const variable, setting = "GIT_CONFIG_PARAMETERS", "'core.looseCompression=1'"
	return variable + "=" + strings.TrimSpace(os.Getenv(variable)+" "+setting)
}

// settings is one fault's part of the environment, under its own prefix. The
// Git it runs for whatever it does not fail is the next fault of its chain,
// and the real one at the end of it.
func (f *GitFault) settings() []string {
	realGit := f.realGit
	if f.next != nil {
		realGit = filepath.Join(f.next.dir, "git")
	}
	realKey := "DISPAT_IT_GIT_REAL"
	if f.prefix != gitFaultPrefix {
		realKey = f.prefix + "REAL"
	}
	code := f.Code
	if code == 0 {
		code = 1
	}
	onward := "0"
	if f.Onward {
		onward = "1"
	}
	after := "0"
	if f.After {
		after = "1"
	}
	hold := "0"
	if f.Hold {
		hold = "1"
	}
	output := f.Output
	outputFile := ""
	if strings.ContainsRune(output, '\x00') {
		outputFile = filepath.Join(f.dir, "fault-output")
		if err := os.WriteFile(outputFile, []byte(output), 0o600); err != nil {
			f.t.Fatalf("writing Git fault output: %v", err)
		}
		output = ""
	}
	return []string{
		realKey + "=" + realGit,
		f.prefix + "PATTERN=" + f.Pattern,
		f.prefix + "FIRST_INPUT_LINE=" + f.FirstInputLine,
		f.prefix + "CODE=" + strconv.Itoa(code),
		f.prefix + "NTH=" + strconv.Itoa(f.Nth),
		f.prefix + "ONWARD=" + onward,
		f.prefix + "THROUGH=" + strconv.Itoa(f.Through),
		f.prefix + "AFTER=" + after,
		f.prefix + "OUTPUT=" + output,
		f.prefix + "OUTPUT_FILE=" + outputFile,
		f.prefix + "DIR=" + f.matches,
		f.prefix + "HOLD=" + hold,
		f.prefix + "HOLD_DIR=" + f.dir,
		f.prefix + "ARM=" + f.ArmAfter,
		f.prefix + "OUTPUT_WINDOW_FILE=" + f.WhileOutput.File,
		f.prefix + "OUTPUT_WINDOW_MARKER=" + f.WhileOutput.Marker,
		f.prefix + "OUTPUT_WINDOW_END=" + f.WhileOutput.EndFile,
	}
}

// IsHeld reports whether a held invocation has started waiting for Resume.
func (f *GitFault) IsHeld() bool {
	_, err := os.Stat(filepath.Join(f.dir, "held"))
	return err == nil
}

// HeldPID names the waiting wrapper process so a crash test can kill it
// without resuming a remote write after the parent process has died.
func (f *GitFault) HeldPID() int {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, gitFaultHeldPIDFile))
	require.NoError(f.t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	require.NoError(f.t, err)
	return pid
}

// Resume lets every held invocation run the real command, and every later
// selected invocation run without waiting.
func (f *GitFault) Resume() {
	f.t.Helper()
	require.NoError(f.t, os.WriteFile(filepath.Join(f.dir, "resumed"), nil, 0o644))
}

// Matches is how many invocations the pattern has selected so far, across
// every run the environment was handed to — the count a scenario asserts on
// when what it is proving is that the call was made at all.
func (f *GitFault) Matches() int {
	f.t.Helper()
	entries, err := os.ReadDir(f.matches)
	require.NoError(f.t, err)
	return len(entries)
}

// Record is the fault's account of what it saw, for a failure message: the
// invocation that armed it, then every matched invocation by ordinal, with
// the time it started and whether it was held.
func (f *GitFault) Record() string {
	f.t.Helper()
	var record strings.Builder
	if armed, err := os.ReadFile(filepath.Join(f.dir, "armed")); err == nil {
		record.WriteString("armed: " + string(armed))
	}
	entries, err := os.ReadDir(f.matches)
	if err != nil {
		return record.String() + err.Error()
	}
	ordinals := make([]int, 0, len(entries))
	for _, entry := range entries {
		if ordinal, err := strconv.Atoi(entry.Name()); err == nil {
			ordinals = append(ordinals, ordinal)
		}
	}
	slices.Sort(ordinals)
	for _, ordinal := range ordinals {
		dir := filepath.Join(f.matches, strconv.Itoa(ordinal))
		argv, _ := os.ReadFile(filepath.Join(dir, "argv"))
		state := "passed"
		if _, err := os.Stat(filepath.Join(dir, "held")); err == nil {
			state = "held"
		}
		fmt.Fprintf(&record, "%d %s: %s", ordinal, state, argv)
	}
	return record.String()
}

// gitFaultScript is the stand-in itself.
//
// The ordinal is claimed with `mkdir`, which is the one counter a shell can
// keep without a race: a release forks Git from several goroutines at once,
// and a read-modify-write of a counter file would hand two of them the same
// number. Whoever creates the directory owns that ordinal.
//
// The pattern is expanded unquoted in the `case` word, which is what makes it
// a glob rather than a literal; a `case` pattern is not field-split, so a
// glob may contain spaces and select a whole command line.
const gitFaultScript = `#!/bin/sh
# Written by tests/integration/internal/harness/gitfault.go. It stands in for
# git on the PATH of one dispat process and passes everything it is not asked
# about through to the real one.
input_read=0
input_has_newline=1
first_input_line=
run_real_git() {
	if [ "$input_read" -eq 1 ]; then
		{ printf '%s' "$first_input_line"; if [ "$input_has_newline" -eq 1 ]; then printf '\n'; fi; cat; } | "$DISPAT_IT_GIT_REAL" "$@"
	else
		"$DISPAT_IT_GIT_REAL" "$@"
	fi
}
pass_through() {
	if [ "$input_read" -eq 1 ]; then
		run_real_git "$@"
		exit "$?"
	fi
	exec "$DISPAT_IT_GIT_REAL" "$@"
}
drain_request_input() {
	# A replacement reply must consume a finite request dispat writes on stdin
	# before it reads the reply, or the early exit can make dispat's write fail
	# with EPIPE instead of reporting the malformed reply the scenario meant to
	# test. Those requests end: LocalGitx.runStream hands os/exec a reader that
	# is not a file (services/dispat/internal/gitx/gitx.go:835-836), so os/exec
	# copies it and closes the pipe at its end; the mining mailbox does the same
	# (services/dispat/internal/mining/git.go git). The finite requests are
	# log --no-walk=unsorted --stdin, hash-object --stdin and --stdin-paths, and
	# update-ref --stdin. Skip only the global options LocalGitx prepends,
	# inspecting verb and option tokens rather than matching words inside paths
	# or configuration values. cat-file --batch is interactive: it answers each
	# request while the caller keeps stdin open, so it must never wait for EOF.
	# After already let the real command consume its own request.
	[ "$DISPAT_IT_GIT_FAULT_AFTER" -eq 0 ] || return 0
	while [ "$#" -gt 0 ]; do
		case "$1" in
		-c|-C)
			[ "$#" -ge 2 ] || return 0
			shift 2
			;;
		log)
			if [ "$#" -ge 3 ] && [ "$2" = "--no-walk=unsorted" ] && [ "$3" = "--stdin" ]; then
				cat >/dev/null
				return "$?"
			fi
			return 0
			;;
		hash-object|update-ref)
			shift
			for option in "$@"; do
				case "$option" in
				--stdin|--stdin-paths)
					cat >/dev/null
					return "$?"
					;;
				esac
			done
			return 0
			;;
		*) return 0 ;;
		esac
	done
}
if [ -n "$DISPAT_IT_GIT_FAULT_ARM" ] && [ ! -f "$DISPAT_IT_GIT_FAULT_HOLD_DIR/armed" ]; then
	case "$*" in
	$DISPAT_IT_GIT_FAULT_ARM) printf '%s %s\n' "$(date +%s.%N)" "$*" > "$DISPAT_IT_GIT_FAULT_HOLD_DIR/armed" ;;
	esac
	exec "$DISPAT_IT_GIT_REAL" "$@"
fi
case "$*" in
$DISPAT_IT_GIT_FAULT_PATTERN)
	if [ -n "$DISPAT_IT_GIT_FAULT_OUTPUT_WINDOW_FILE" ]; then
		if [ -f "$DISPAT_IT_GIT_FAULT_OUTPUT_WINDOW_END" ] ||
			! grep -Fq -- "$DISPAT_IT_GIT_FAULT_OUTPUT_WINDOW_MARKER" "$DISPAT_IT_GIT_FAULT_OUTPUT_WINDOW_FILE"; then
			pass_through "$@"
		fi
	fi
	if [ -n "$DISPAT_IT_GIT_FAULT_FIRST_INPUT_LINE" ]; then
		input_read=1
		if ! IFS= read -r first_input_line; then
			input_has_newline=0
			pass_through "$@"
		fi
		if [ "$first_input_line" != "$DISPAT_IT_GIT_FAULT_FIRST_INPUT_LINE" ]; then
			pass_through "$@"
		fi
	fi
	# Claimed directories form a contiguous prefix. Find its first hole with
	# shell builtins; probing every earlier ordinal with mkdir becomes quadratic
	# when a worker verifies hundreds of signed Git objects. Another invocation
	# may claim the hole meanwhile, so the final mkdir still arbitrates the race.
	lower=0
	upper=1
	while [ -d "$DISPAT_IT_GIT_FAULT_DIR/$upper" ]; do
		lower=$upper
		upper=$((upper * 2))
	done
	while [ $((lower + 1)) -lt "$upper" ]; do
		middle=$(((lower + upper) / 2))
		if [ -d "$DISPAT_IT_GIT_FAULT_DIR/$middle" ]; then
			lower=$middle
		else
			upper=$middle
		fi
	done
	ordinal=$upper
	while ! mkdir "$DISPAT_IT_GIT_FAULT_DIR/$ordinal" 2>/dev/null; do
		ordinal=$((ordinal + 1))
	done
	printf '%s %s\n' "$(date +%s.%N)" "$*" > "$DISPAT_IT_GIT_FAULT_DIR/$ordinal/argv"
	selected=0
	if [ "$DISPAT_IT_GIT_FAULT_NTH" -eq 0 ]; then
		selected=1
	elif [ "$DISPAT_IT_GIT_FAULT_ONWARD" -eq 1 ]; then
		if [ "$ordinal" -ge "$DISPAT_IT_GIT_FAULT_NTH" ]; then
			selected=1
		fi
		if [ "$DISPAT_IT_GIT_FAULT_THROUGH" -gt 0 ] && [ "$ordinal" -gt "$DISPAT_IT_GIT_FAULT_THROUGH" ]; then
			selected=0
		fi
	elif [ "$ordinal" -eq "$DISPAT_IT_GIT_FAULT_NTH" ]; then
		selected=1
	fi
	if [ "$selected" -eq 1 ]; then
		if [ "$DISPAT_IT_GIT_FAULT_HOLD" -eq 1 ]; then
			printf '%s\n' "$$" > "$DISPAT_IT_GIT_FAULT_HOLD_DIR/held-pid"
			: > "$DISPAT_IT_GIT_FAULT_DIR/$ordinal/held"
			: > "$DISPAT_IT_GIT_FAULT_HOLD_DIR/held"
			while [ ! -f "$DISPAT_IT_GIT_FAULT_HOLD_DIR/resumed" ]; do
				sleep 0.1
			done
			pass_through "$@"
		fi
		if [ "$DISPAT_IT_GIT_FAULT_AFTER" -eq 1 ]; then
			if [ -n "$DISPAT_IT_GIT_FAULT_OUTPUT" ] || [ -n "$DISPAT_IT_GIT_FAULT_OUTPUT_FILE" ]; then
				run_real_git "$@" >/dev/null || exit "$?"
			else
				run_real_git "$@" || exit "$?"
			fi
		fi
		if [ -n "$DISPAT_IT_GIT_FAULT_OUTPUT_FILE" ]; then
			drain_request_input "$@" || exit "$?"
			cat "$DISPAT_IT_GIT_FAULT_OUTPUT_FILE"
			exit 0
		fi
		if [ -n "$DISPAT_IT_GIT_FAULT_OUTPUT" ]; then
			drain_request_input "$@" || exit "$?"
			printf '%s' "$DISPAT_IT_GIT_FAULT_OUTPUT"
			exit 0
		fi
		echo "` + GitFaultMarker + ` $*" >&2
		exit "$DISPAT_IT_GIT_FAULT_CODE"
	fi
	;;
esac
pass_through "$@"
`
