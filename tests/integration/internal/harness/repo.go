package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Repo is a disposable git monorepo driven through the real dispat and
// tsmark binaries. It mirrors the fixture pattern of the cli package's own
// end-to-end tests (initRepo + a "git" closure), promoted to a reusable type
// because this module cannot — by design — reach into that internal package.
type Repo struct {
	T    testing.TB
	Root string

	dispatBin, tsmarkBin string
	// workDir is the folder invocations run *from*, empty for the test
	// process's own. See WorkFrom.
	workDir string
}

// New creates an empty git repository in a fresh temp directory. Tests still
// need to write a config and seed at least one package before a run does
// anything.
func New(t testing.TB) *Repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dispatBin, tsmarkBin := Build(t)
	r := &Repo{T: t, Root: t.TempDir(), dispatBin: dispatBin, tsmarkBin: tsmarkBin}
	r.Git("init", "-q")
	// Pin the branch name instead of inheriting the host's init.defaultBranch,
	// which differs between developer machines and CI runners. Anything that
	// pushes, clones or names a branch would otherwise pass in one environment
	// and quietly prove nothing in the other.
	r.Git("symbolic-ref", "HEAD", "refs/heads/"+DefaultBranch)
	r.Git("config", "user.email", "integration@dispat.test")
	r.Git("config", "user.name", "dispat integration")
	return r
}

// DefaultBranch is the branch every harness repository and bare remote starts
// on.
const DefaultBranch = "main"

const bareRemoteAutoGCConfig = "gc.auto"
const bareRemoteAutoGCDisabled = "0"
const bareRemoteReceiveAutoGCConfig = "receive.autogc"
const bareRemoteReceiveAutoGCDisabled = "false"

// Clone makes a second working copy of a repository from a URL, on the same
// footing as one New created: the binaries under test, the fixture identity
// and the same invocation plumbing.
//
// It exists because some checkouts can only be made the way a CI runner makes
// them. A fleet of linked repositories is one: what a release reads is the
// tree a clone materializes, and a scenario that assembled that tree by hand
// would be asserting about its own fixture rather than about the checkout an
// operator actually releases from.
func Clone(t testing.TB, url string) *Repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dispatBin, tsmarkBin := Build(t)
	root := filepath.Join(t.TempDir(), "clone")
	out, err := gitCommand("clone", "-q", url, root).CombinedOutput()
	require.NoError(t, err, "git clone %s: %s", url, out)
	r := &Repo{T: t, Root: root, dispatBin: dispatBin, tsmarkBin: tsmarkBin}
	r.Git("config", "user.email", "integration@dispat.test")
	r.Git("config", "user.name", "dispat integration")
	return r
}

// CloneWithoutTags is Clone with the tags left behind: a complete history and
// no release records at all.
//
// It is the checkout of a CI runner that asked for one without them, and it
// is the shape a release has to refuse rather than plan from, because every
// version the repository ever published looks unreleased in it.
func CloneWithoutTags(t testing.TB, url string) *Repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dispatBin, tsmarkBin := Build(t)
	root := filepath.Join(t.TempDir(), "clone")
	out, err := gitCommand("clone", "-q", "--no-tags", url, root).CombinedOutput()
	require.NoError(t, err, "git clone --no-tags %s: %s", url, out)
	r := &Repo{T: t, Root: root, dispatBin: dispatBin, tsmarkBin: tsmarkBin}
	r.Git("config", "user.email", "integration@dispat.test")
	r.Git("config", "user.name", "dispat integration")
	return r
}

// CloneShallow is Clone with only the tip commit fetched, which is the
// checkout a CI runner that asked for a fast one gets.
//
// Git ignores --depth over a plain local path and says so, so the URL is
// asked for over the file transport, where the depth is honoured. What it
// produces is a repository dispat refuses to release from, and a refusal is
// only worth asserting against a checkout that is genuinely shallow.
func CloneShallow(t testing.TB, url string) *Repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dispatBin, tsmarkBin := Build(t)
	root := filepath.Join(t.TempDir(), "clone")
	out, err := gitCommand("clone", "-q", "--depth", "1", "file://"+url, root).CombinedOutput()
	require.NoError(t, err, "git clone --depth 1 %s: %s", url, out)
	r := &Repo{T: t, Root: root, dispatBin: dispatBin, tsmarkBin: tsmarkBin}
	r.Git("config", "user.email", "integration@dispat.test")
	r.Git("config", "user.name", "dispat integration")
	return r
}

// WorkFrom makes every later invocation run *from* this folder of the
// repository, the way a shell in that folder would. Only what dispat reads
// from the current directory notices — the `.env` file — since the harness
// passes --root either way.
func (r *Repo) WorkFrom(relPath ...string) {
	r.workDir = r.Path(relPath...)
}

// Path joins parts onto the repository root.
func (r *Repo) Path(parts ...string) string {
	return filepath.Join(append([]string{r.Root}, parts...)...)
}

// Git runs `git -C <root> <args...>`, failing the test on error, and returns
// trimmed combined output.
func (r *Repo) Git(args ...string) string {
	r.T.Helper()
	out, err := gitCommand(append([]string{"-C", r.Root}, args...)...).CombinedOutput()
	require.NoError(r.T, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

// WriteFile writes a file relative to the repository root, creating parent
// directories as needed. It does not stage or commit anything.
func (r *Repo) WriteFile(relPath, contents string) {
	r.T.Helper()
	full := r.Path(relPath)
	require.NoError(r.T, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(r.T, os.WriteFile(full, []byte(contents), 0o644))
}

// Remove deletes a file relative to the repository root — typically an
// untracked failure marker a scenario plants and later lifts, without
// needing a commit either way.
func (r *Repo) Remove(relPath string) {
	r.T.Helper()
	require.NoError(r.T, os.Remove(r.Path(relPath)))
}

// WriteConfig writes the repository's dispat.json (the --config default).
func (r *Repo) WriteConfig(cfg string) { r.WriteFile("dispat.json", cfg) }

// SeedPackage creates a package folder with one tracked file whose content
// is the package name plus a newline, so the package exists as a
// discoverable direct sub-folder of spacePath (relative to the root, e.g.
// "packages/libs") before any commit.
func (r *Repo) SeedPackage(spacePath, name string) {
	r.WriteFile(filepath.Join(spacePath, name, "main.txt"), name+"\n")
}

// AddBareRemote creates a bare repository in a fresh temp directory and
// registers it as "origin", returning its path — the fixture of every push
// scenario.
func (r *Repo) AddBareRemote() string {
	r.T.Helper()
	bare := r.T.TempDir()
	r.Git("init", "-q", "--bare", bare)
	// Detached receive-side maintenance must not outlive a disposable remote.
	for _, setting := range [][2]string{
		{bareRemoteAutoGCConfig, bareRemoteAutoGCDisabled},
		{bareRemoteReceiveAutoGCConfig, bareRemoteReceiveAutoGCDisabled},
	} {
		out, err := gitCommand("-C", bare, "config", setting[0], setting[1]).CombinedOutput()
		require.NoError(r.T, err, "git config %s: %s", setting[0], out)
	}
	// Same reason as New: a bare repository's HEAD decides what a later clone
	// checks out, and a clone landing on an unborn branch pushes somewhere the
	// original never tracks.
	out, err := gitCommand("-C", bare, "symbolic-ref", "HEAD", "refs/heads/"+DefaultBranch).CombinedOutput()
	require.NoError(r.T, err, "git symbolic-ref: %s", out)
	r.Git("remote", "add", "origin", bare)
	return bare
}

// Commit stages every change and commits it with msg.
func (r *Repo) Commit(msg string) {
	r.T.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "-m", msg)
}

// CommitAs stages every change and commits it under a named git identity.
//
// New puts one fixed identity on the repository, which is the right default:
// almost nothing a release does depends on who wrote a commit. Attribution
// does, and it cannot be tested at all until two commits are by two different
// people, so this is the one helper that steps around the fixture identity.
// The identity is passed per invocation rather than configured, so a test can
// alternate authors without leaving the repository in a changed state.
func (r *Repo) CommitAs(name, email, msg string) {
	r.T.Helper()
	r.Git("add", "-A")
	r.Git("-c", "user.name="+name, "-c", "user.email="+email, "commit", "-q", "-m", msg)
}

// CommitEmpty commits msg with no file changes — a directive-only unit that
// needs no content of its own (a hold, a resume, a cancel, a graduation).
func (r *Repo) CommitEmpty(msg string) {
	r.T.Helper()
	r.Git("commit", "-q", "--allow-empty", "-m", msg)
}

// TagList returns every tag in the repository.
func (r *Repo) TagList() []string {
	out := r.Git("tag")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// IsTagged reports whether the exact tag name exists. For "was this package
// tagged at all", use TagCount with the "pkg@" prefix — an exact match
// against a bare prefix is always false and would pass vacuously.
func (r *Repo) IsTagged(name string) bool {
	for _, t := range r.TagList() {
		if t == name {
			return true
		}
	}
	return false
}

// TagCount returns how many tags start with prefix — the idiom for "how many
// releases has pkg had" (prefix "pkg@"), which is how the catch-up and
// convergence scenarios assert that a package was, or was not, re-released.
func (r *Repo) TagCount(prefix string) int {
	n := 0
	for _, t := range r.TagList() {
		if strings.HasPrefix(t, prefix) {
			n++
		}
	}
	return n
}

// TsmarkScript returns a shell command usable as any script or hook entry:
// it appends "<label> start <ns>" / "<label> end <ns>" lines to logFile
// (relative to the repository root), sleeping in between. label is
// interpolated into the command line unquoted, so a caller may pass a shell
// expression such as "$DISPAT_PACKAGE" to get one shared script definition
// that labels itself per invocation, or a plain literal for a fixed label.
func (r *Repo) TsmarkScript(logFile, label string, sleep time.Duration) string {
	return fmt.Sprintf("%s %s %s %d",
		shQuote(r.tsmarkBin), shQuote(r.Path(logFile)), label, sleep.Milliseconds())
}

// TsmarkCommandOptions places a shell command inside a measured interval.
type TsmarkCommandOptions struct {
	LogFile string
	Label   string
	Sleep   time.Duration
	Command string
}

const tsmarkCommandScriptFormat = "%s %s %s %d -- sh -c %s"

// TsmarkCommandScript records the command's entire lifetime, including a
// bounded wait inside it. A failed command leaves a complete interval and
// fails the enclosing stage with its original exit status.
func (r *Repo) TsmarkCommandScript(options TsmarkCommandOptions) string {
	return fmt.Sprintf(tsmarkCommandScriptFormat,
		shQuote(r.tsmarkBin), shQuote(r.Path(options.LogFile)), options.Label,
		options.Sleep.Milliseconds(), shQuote(options.Command))
}

// Timeline parses logFile (relative to the repository root) as a tsmark log.
func (r *Repo) Timeline(logFile string) []Interval {
	return ParseTimeline(r.T, r.Path(logFile))
}

// RunResult is the outcome of one dispat invocation.
type RunResult struct {
	Code           int
	Stdout, Stderr string
	Events         []Event
}

// Status runs `dispat status`.
func (r *Repo) Status(flags ...string) RunResult {
	return r.run(append([]string{"status"}, flags...)...)
}

// StatusOK runs `dispat status` and requires exit code 0.
func (r *Repo) StatusOK(flags ...string) RunResult {
	r.T.Helper()
	return r.requireOK(r.Status(flags...))
}

// Release runs `dispat release` (also the default command with no verb).
func (r *Repo) Release(flags ...string) RunResult {
	return r.run(flags...)
}

// RunScript runs `dispat run <name>`.
func (r *Repo) RunScript(name string, flags ...string) RunResult {
	return r.run(append([]string{"run", name}, flags...)...)
}

// RunScriptOK runs `dispat run <name>` and requires exit code 0.
func (r *Repo) RunScriptOK(name string, flags ...string) RunResult {
	r.T.Helper()
	return r.requireOK(r.RunScript(name, flags...))
}

// Command runs an arbitrary dispat invocation — "init", "test", "preview", a
// bare run-script word — for the commands the named helpers above do not
// cover. --root is appended like everywhere else.
func (r *Repo) Command(args ...string) RunResult {
	return r.run(args...)
}

// CommandAt runs an arbitrary dispat invocation with --root pointing at a
// folder *inside* the repository (relPath, relative to its root) instead of
// the root itself — how a user standing in a package folder invokes the CLI,
// which is what the config ascent and the run shorthand's package narrowing
// exist for.
func (r *Repo) CommandAt(relPath string, args ...string) RunResult {
	return r.runAt(r.Path(relPath), args...)
}

// ReleaseOK runs `dispat release` and requires exit code 0, with the run's
// output in the failure message. Scenarios expecting a non-zero exit — a
// failing package, a refused release — use plain Release and assert the code
// themselves.
func (r *Repo) ReleaseOK(flags ...string) RunResult {
	r.T.Helper()
	return r.requireOK(r.Release(flags...))
}

func (r *Repo) requireOK(res RunResult) RunResult {
	r.T.Helper()
	require.Equal(r.T, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	return res
}

// CommandEnv runs an arbitrary dispat invocation with extra environment
// pairs appended — how a scenario hands the binary a stage-script
// environment (DISPAT_OUTPUT and friends) it would otherwise only see inside
// a release run.
func (r *Repo) CommandEnv(env []string, args ...string) RunResult {
	r.T.Helper()
	return r.runAtEnv(r.Root, env, "", args...)
}

// CommandRootEnv runs this fixture's binary against another checkout of the
// same repository, such as a linked worktree on another filesystem.
func (r *Repo) CommandRootEnv(root string, env []string, args ...string) RunResult {
	r.T.Helper()
	return r.runAtEnv(root, env, "", args...)
}

// CommandInput runs an arbitrary dispat invocation with stdin already holding
// the answers — how a scenario drives an interactive prompt (`compute
// --interactive`) through the process boundary rather than through the option
// struct.
func (r *Repo) CommandInput(stdin string, args ...string) RunResult {
	r.T.Helper()
	return r.runAtEnv(r.Root, nil, stdin, args...)
}

// CommandInputEnv is CommandInput with extra environment pairs, for a prompt
// whose accepted answer then does work the environment has to permit.
func (r *Repo) CommandInputEnv(env []string, stdin string, args ...string) RunResult {
	r.T.Helper()
	return r.runAtEnv(r.Root, env, stdin, args...)
}

// DispatCommand renders a shell command invoking the dispat binary under
// test with the given arguments — what a scenario writes into a config
// script slot so a release stage runs a nested dispat command, exactly as a
// real flow would.
func (r *Repo) DispatCommand(args ...string) string {
	return shQuote(r.dispatBin) + " " + strings.Join(args, " ")
}

// Shell runs a shell script with the binary under test first on PATH as
// `dispat`, which is what a provisioning script or an install manifest actually
// is: a file of ordinary command lines, run by sh rather than by a test. The
// script is written exactly as its author would write it, and the symlink is
// what makes the name resolve to the binary under test.
//
// The environment is every other invocation's, coverage wiring included, so the
// dispat processes the script spawns contribute their counters like any other
// run's. A script writes its own `set -e` when it wants one: whether a manifest
// stops at the first failure is exactly what some of these scenarios are about.
func (r *Repo) Shell(script string) RunResult {
	r.T.Helper()
	binDir := r.T.TempDir()
	require.NoError(r.T, os.Symlink(r.dispatBin, filepath.Join(binDir, "dispat")))
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = r.Root
	cmd.Env = append(append(baseEnv(), defaultEnv...),
		"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if dir := coverDir(); dir != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+dir)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			r.T.Fatalf("launching the shell: %v", err)
		}
		code = exitErr.ExitCode()
		logSignaledChildExit(r.T, exitErr)
	}
	return RunResult{Code: code, Stdout: stdout.String(), Stderr: stderr.String(), Events: ParseEvents(stdout.String())}
}

// CommandBin runs an arbitrary invocation of a *different* dispat binary —
// one BuildVersioned stamped with a version, or one a self-update just put in
// place. Everything else is the ordinary path, so the counters of the binary
// being driven land in the coverage profile like any other run's.
func (r *Repo) CommandBin(bin string, args ...string) RunResult {
	r.T.Helper()
	return r.runBin(bin, r.Root, nil, "", args...)
}

// CommandBinEnv is CommandBin with extra environment pairs, which is how the
// self-update scenarios turn the update check back on for one invocation.
func (r *Repo) CommandBinEnv(bin string, env []string, args ...string) RunResult {
	r.T.Helper()
	return r.runBin(bin, r.Root, env, "", args...)
}

// run executes the dispat binary against this repository, always appending
// --root. It fails the test only when the binary could not be launched at
// all — a non-zero exit is a normal outcome most scenarios assert on.
func (r *Repo) run(args ...string) RunResult {
	r.T.Helper()
	return r.runAt(r.Root, args...)
}

// runAt is run with an explicit --root value.
func (r *Repo) runAt(root string, args ...string) RunResult {
	r.T.Helper()
	return r.runAtEnv(root, nil, "", args...)
}

// runAtEnv is runAt with extra environment pairs appended and, for the
// commands that ask questions, stdin already holding the answers.
func (r *Repo) runAtEnv(root string, env []string, stdin string, args ...string) RunResult {
	r.T.Helper()
	return r.runBin(r.dispatBin, root, env, stdin, args...)
}

// CommandHere runs an arbitrary dispat invocation from the repository root
// with no --root at all, the way an operator standing there types it. Every
// other helper names the root as an absolute path, which hides whatever the
// binary does with its default `.`.
func (r *Repo) CommandHere(env []string, args ...string) RunResult {
	r.T.Helper()
	return r.launch(launchOptions{bin: r.dispatBin, dir: r.Root, env: env, args: args})
}

// runBin is the single choke point every invocation goes through, whichever
// binary is being driven.
func (r *Repo) runBin(bin, root string, env []string, stdin string, args ...string) RunResult {
	r.T.Helper()
	// An empty workDir inherits the test process's folder.
	return r.launch(launchOptions{bin: bin, dir: r.workDir, env: env, stdin: stdin, args: withRoot(args, root)})
}

// launchOptions is one process start: the binary, the folder it runs from,
// the extra environment pairs, its stdin and its complete argv.
type launchOptions struct {
	bin, dir, stdin string
	env, args       []string
}

// launch starts one dispat process and collects its outcome.
func (r *Repo) launch(options launchOptions) RunResult {
	r.T.Helper()
	bin, env, stdin := options.bin, options.env, options.stdin
	cmd := runBinCommand(bin, options.args)
	cmd.Dir = options.dir
	// No test may reach api.github.com, and most fixtures have no remote to
	// take the release lock on. Both kill switches go in before the caller's
	// own pairs, and exec keeps the last value for a repeated key, so a
	// scenario that wants the update check — or the lock — asks for it back by
	// appending its own value.
	cmd.Env = append(append(baseEnv(), defaultEnv...), env...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	if dir := coverDir(); dir != "" {
		// The instrumented binary (see binary.go) writes its counters here.
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+dir)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			r.T.Fatalf("launching dispat: %v", err)
		}
		code = exitErr.ExitCode()
		logSignaledChildExit(r.T, exitErr)
	}
	return RunResult{Code: code, Stdout: stdout.String(), Stderr: stderr.String(), Events: ParseEvents(stdout.String())}
}

// withRoot appends dispat's own --root to an invocation, ahead of any `--`
// the scenario typed.
//
// `--root` is dispat's flag, not the script's, and everything after `--`
// belongs to whatever `dispat run` or `dispat exec` is about to execute. A
// scenario forwarding arguments would otherwise hand the script the harness's
// plumbing and leave the binary pointed at the test process's own working
// directory. Without a `--`, this is the append it always was.
func withRoot(args []string, root string) []string {
	at := len(args)
	for i, a := range args {
		if a == "--" {
			at = i
			break
		}
	}
	full := make([]string, 0, len(args)+2)
	full = append(full, args[:at]...)
	full = append(full, "--root", root)
	return append(full, args[at:]...)
}

// defaultEnv is what every invocation starts from unless the scenario says
// otherwise. See runBin for why each entry is here.
var defaultEnv = []string{"DISPAT_UPDATE_CHECK=0", "DISPAT_UNSAFE_DISABLE_LOCK=true"}

// itEnvPrefix is the suite's own namespace in the environment: the fixtures
// name it in their configs (token-env, static env) and it must reach the
// binary, unlike everything else dispat spells DISPAT_.
const itEnvPrefix = "DISPAT_IT_"

// baseEnv is the parent environment with dispat's own variables taken out.
//
// The binary reads DISPAT_* from its environment as a matter of design:
// DISPAT_PACKAGE tells a nested step whose environment it was handed, and the
// release variables are exactly what `dispat exec --env` is asked to produce
// or not produce. Inheriting them means the fixture is no longer the only
// thing deciding what the binary sees.
//
// That is not hypothetical. This suite runs as the `dispat` package's
// tests:integration script, so its own parent is a `dispat run` sweep that
// exports a full release environment — and a test asserting a version is
// absent outside a release would read the sweep's instead, and pass or fail on
// how it was invoked rather than on what it tests.
//
// Everything else is inherited: PATH, HOME and the Go toolchain variables are
// what let the binary run at all. defaultEnv is appended afterwards, so the
// two kill switches survive being stripped here.
func baseEnv() []string {
	all := inheritedEnv()
	out := make([]string, 0, len(all))
	for _, kv := range all {
		if strings.HasPrefix(kv, "DISPAT_") && !strings.HasPrefix(kv, itEnvPrefix) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// gitRepositoryEnv are the variables that point Git at a repository other
// than the one it finds from its working directory: what
// `git rev-parse --local-env-vars` lists, less the ones that carry
// configuration (GIT_CONFIG_PARAMETERS, GIT_CONFIG_COUNT), which Git itself
// keeps when it enters a submodule. Git before 2.40 also lists
// GIT_INTERNAL_SUPER_PREFIX.
//
// A caller that runs this suite from a Git hook or under `git rebase --exec`
// has GIT_DIR set, and every fixture would then init, commit and tag in the
// caller's repository instead of its own temporary one.
var gitRepositoryEnv = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_CONFIG",
	"GIT_OBJECT_DIRECTORY",
	"GIT_DIR",
	"GIT_WORK_TREE",
	"GIT_IMPLICIT_WORK_TREE",
	"GIT_GRAFT_FILE",
	"GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS",
	"GIT_REPLACE_REF_BASE",
	"GIT_PREFIX",
	"GIT_SHALLOW_FILE",
	"GIT_COMMON_DIR",
	"GIT_INTERNAL_SUPER_PREFIX",
}

// init clears gitRepositoryEnv from the test process itself: every test binary
// that starts git imports this package, and many of its tests start git with
// exec.Command directly rather than through the harness.
func init() {
	if err := scrubGitRepositoryEnv(); err != nil {
		panic(err)
	}
}

func scrubGitRepositoryEnv() error {
	for _, name := range gitRepositoryEnv {
		if err := os.Unsetenv(name); err != nil {
			return fmt.Errorf("clear %s from the test process: %w", name, err)
		}
	}
	return nil
}

// inheritedEnv is the parent environment without gitRepositoryEnv, the base of
// every process the harness starts.
func inheritedEnv() []string {
	all := os.Environ()
	out := make([]string, 0, len(all))
	for _, kv := range all {
		if isGitRepositoryEnv(kv) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func isGitRepositoryEnv(kv string) bool {
	name, _, _ := strings.Cut(kv, "=")
	for _, repositoryName := range gitRepositoryEnv {
		if name == repositoryName {
			return true
		}
	}
	return false
}

// gitCommand is `git <args...>` in the inherited environment, so a fixture's
// Git works on the repository its arguments name.
func gitCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Env = inheritedEnv()
	return cmd
}

// LockEnabled is what a lock scenario appends to bring the release lock back
// for one run, on top of a repository that has a remote to take it on.
var LockEnabled = []string{"DISPAT_UNSAFE_DISABLE_LOCK=false"}

// Proc is a dispat invocation started but not waited for — the fixture of the
// interruption scenarios, which signal the process mid-run and then assert on
// its outcome.
type Proc struct {
	repo           *Repo
	cmd            *exec.Cmd
	scope          processScope
	stdout, stderr *synchronizedBuffer
	stdoutPath     string
}

// synchronizedBuffer lets a test snapshot a serving process's log while
// os/exec is still writing it. One Write can append a partial line;
// ParseEvents ignores it until a later snapshot includes the rest.
type synchronizedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *synchronizedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *synchronizedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// StartRelease launches `dispat release` (with --root appended, coverage
// wiring included) and returns without waiting. The caller drives the process
// through Signal and collects the outcome with Wait.
func (r *Repo) StartRelease(flags ...string) *Proc {
	r.T.Helper()
	return r.StartReleaseEnv(nil, flags...)
}

// StartReleaseEnv is StartRelease with extra environment pairs appended, for
// the scenarios that interrupt a run the release lock is guarding.
func (r *Repo) StartReleaseEnv(env []string, flags ...string) *Proc {
	r.T.Helper()
	return r.StartReleaseEnvRecordingOutput("", env, flags...)
}

// StartReleaseEnvRecordingOutput lets a stand-in observe a log event before
// dispat can start its next child process. A pipe copied by the test process
// provides no such ordering. An empty path keeps the usual in-memory capture.
func (r *Repo) StartReleaseEnvRecordingOutput(path string, env []string, flags ...string) *Proc {
	r.T.Helper()
	full := append(append([]string{}, flags...), "--root", r.Root)
	cmd := exec.Command(r.dispatBin, full...)
	cmd.Env = append(append(baseEnv(), defaultEnv...), env...)
	if dir := coverDir(); dir != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+dir)
	}
	var stdout, stderr synchronizedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if path != "" {
		output, err := os.Create(path)
		require.NoError(r.T, err, "opening dispat stdout")
		defer output.Close()
		cmd.Stdout = output
	}
	scope, err := startScopedProcess(cmd)
	require.NoError(r.T, err, "launching dispat")
	r.T.Cleanup(scope.close)
	return &Proc{repo: r, cmd: cmd, scope: scope, stdout: &stdout, stderr: &stderr, stdoutPath: path}
}

// StartCommandEnv launches dispat with exactly the given arguments, in the
// repository folder, with extra environment pairs appended, and returns
// without waiting.
//
// It appends no --root of its own, which is what separates it from
// StartReleaseEnv: an inherited workspace context is carried in the
// environment and an explicit --root is precisely the flag that refuses it,
// so a scenario about a nested invocation cannot use a starter that adds one.
func (r *Repo) StartCommandEnv(env []string, args ...string) *Proc {
	r.T.Helper()
	return r.StartCommandBinEnv(r.dispatBin, env, args...)
}

// StartCommandBinEnv is StartCommandEnv with another dispat binary, for a
// scenario that pairs this build with an earlier release.
func (r *Repo) StartCommandBinEnv(bin string, env []string, args ...string) *Proc {
	r.T.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = r.Root
	cmd.Env = append(append(baseEnv(), defaultEnv...), env...)
	if dir := coverDir(); dir != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+dir)
	}
	var stdout, stderr synchronizedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	scope, err := startScopedProcess(cmd)
	require.NoError(r.T, err, "launching dispat")
	r.T.Cleanup(scope.close)
	return &Proc{repo: r, cmd: cmd, scope: scope, stdout: &stdout, stderr: &stderr}
}

// Signal delivers sig to the running dispat process (os.Interrupt is what a
// Ctrl-C or a CI cancellation sends).
func (p *Proc) Signal(sig os.Signal) {
	p.repo.T.Helper()
	require.NoError(p.repo.T, p.cmd.Process.Signal(sig))
}

// waitLimit is how long Wait lets a started process run on. Every scenario that
// starts one either signals it or lets a short script finish, and the longest
// script the suite writes sleeps thirty seconds, so a process still alive after
// this is one that will never exit. Left unbounded, one such process held the
// whole suite until `go test -timeout` fired an hour later, and the gate
// reported a timeout rather than the test that caused it.
const waitLimit = 3 * time.Minute
const minimumProcessWaitLimit = 0
const processWaitLimitError = "process wait limit must be positive"
const killedProcessWaitLimit = 10 * time.Second
const killedProcessGroupWaitErrorFormat = "process scope for %q did not stop within %s: %v"
const processScopeFinishErrorFormat = "process scope for %q did not close within %s: %v"
const processDescendantOutputOpenErrorFormat = "process %q did not close its output within %s after being killed"

// Wait blocks until the process exits and returns the run's outcome. The
// output buffers also support safe live snapshots through CapturedOutput.
//
// A process that outlives waitLimit is killed and fails the test, with what it
// had printed when the kill let its output be collected.
func (p *Proc) Wait() RunResult {
	return p.WaitFor(waitLimit)
}

// WaitFor bounds one scenario more tightly while preserving the same process
// cleanup and captured diagnostic output as Wait.
func (p *Proc) WaitFor(limit time.Duration) RunResult {
	return p.WaitForDiagnostic(limit, nil)
}

// CapturedOutput snapshots the streams, including while the child is running.
// A live snapshot may end in a partial line; ParseEvents ignores that line.
func (p *Proc) CapturedOutput() (string, string) {
	if p.stdoutPath != "" {
		stdout, err := os.ReadFile(p.stdoutPath)
		if err != nil {
			p.repo.T.Errorf("reading dispat stdout: %v", err)
		}
		return string(stdout), p.stderr.String()
	}
	return p.stdout.String(), p.stderr.String()
}

// KillForDiagnostic ends a worker's process scope before returning its output.
func (p *Proc) KillForDiagnostic(limit time.Duration) RunResult {
	p.repo.T.Helper()
	p.requireWaitLimit(limit)
	defer p.scope.close()
	return p.result(p.waitForKilledProcess(p.waitForExit(), limit))
}

// WaitForDiagnostic observes retained state after a bounded child is killed
// and before the test fails with its captured process output.
func (p *Proc) WaitForDiagnostic(limit time.Duration, onTimeout func()) RunResult {
	p.repo.T.Helper()
	p.requireWaitLimit(limit)
	defer p.scope.close()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	exited := p.waitForExit()
	select {
	case err := <-exited:
		if scopeErr := p.scope.finish(ctx); scopeErr != nil {
			p.repo.T.Fatalf(processScopeFinishErrorFormat, p.cmd.Args, limit, scopeErr)
		}
		return p.result(err)
	case <-ctx.Done():
		p.waitForKilledProcess(exited, killedProcessWaitLimit)
		if onTimeout != nil {
			onTimeout()
		}
		stdout, stderr := p.CapturedOutput()
		p.repo.T.Fatalf("dispat was still running %s after the test began waiting for it, and was killed\nstdout:\n%s\nstderr:\n%s",
			limit, stdout, stderr)
		return RunResult{}
	}
}

func (p *Proc) requireWaitLimit(limit time.Duration) {
	p.repo.T.Helper()
	if limit <= minimumProcessWaitLimit {
		p.repo.T.Fatal(processWaitLimitError)
	}
}

func (p *Proc) waitForExit() <-chan error {
	exited := make(chan error, 1)
	go func() { exited <- p.cmd.Wait() }()
	return exited
}

func (p *Proc) waitForKilledProcess(exited <-chan error, limit time.Duration) error {
	p.repo.T.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	if err := p.scope.terminate(ctx, p.cmd.Process); err != nil {
		p.repo.T.Fatalf(killedProcessGroupWaitErrorFormat, p.cmd.Args, limit, err)
	}
	select {
	case err := <-exited:
		return err
	case <-ctx.Done():
		p.repo.T.Fatalf(processDescendantOutputOpenErrorFormat, p.cmd.Args, limit)
		return ctx.Err()
	}
}

func (p *Proc) result(err error) RunResult {
	p.repo.T.Helper()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			p.repo.T.Fatalf("waiting for dispat: %v", err)
		}
		code = exitErr.ExitCode()
		logSignaledChildExit(p.repo.T, exitErr)
	}
	stdout, stderr := p.CapturedOutput()
	return RunResult{Code: code, Stdout: stdout, Stderr: stderr, Events: ParseEvents(stdout)}
}

const (
	signaledChildExitCode         = -1
	signaledChildDiagnosticFormat = "child exited by signal: error=%q process_status=%#v"
)

// ExitCode collapses every terminating signal to -1. Keep the raw status so a
// native test failure can distinguish a broken pipe from a killed process.
func logSignaledChildExit(t testing.TB, exitErr *exec.ExitError) {
	t.Helper()
	if exitErr.ExitCode() != signaledChildExitCode {
		return
	}
	t.Logf(signaledChildDiagnosticFormat, exitErr.Error(), exitErr.ProcessState.Sys())
}

// ShQuote single-quotes s for safe interpolation into a /bin/sh -c command
// line (the shell every script in these tests runs through by default).
//
// Exported because a scenario writing its own script needs the same quoting:
// a temporary path in a build script is the harness's own problem in exactly
// the way it is the scenario's, and a second copy of the rule is a second
// place for it to be wrong.
func ShQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shQuote is ShQuote under the name this package's own callers use.
func shQuote(s string) string { return ShQuote(s) }
