package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	callerRepositoryFolder = "caller"
	ownRepositoryFolder    = "own"
	callerIndexFile        = "caller-index"
	cloneFolder            = "clone"
	fixtureCommitMessage   = "fixture commit"
	fixtureFileName        = "fixture.txt"
	fixtureFileContents    = "fixture\n"
	fixtureFileMode        = 0o644
	fixtureUserEmail       = "integration@dispat.test"
	fixtureUserName        = "dispat integration"
)

// gitConfigurationEnv are the entries of `git rev-parse --local-env-vars`
// that carry configuration rather than a repository location.
var gitConfigurationEnv = []string{"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT"}

func TestHarnessGitIgnoresCallerRepositoryEnvironment(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	caller, callerGitDir := poisonWithCallerRepository(t)

	r := &Repo{T: t, Root: t.TempDir()}
	r.Git("init", "-q")
	r.Git("config", "user.email", fixtureUserEmail)
	r.Git("config", "user.name", fixtureUserName)
	r.WriteFile(fixtureFileName, fixtureFileContents)
	r.Commit(fixtureCommitMessage)
	bare := r.AddBareRemote()
	r.Git("push", "-q", "origin", "HEAD:refs/heads/"+DefaultBranch)

	require.Equal(t, filepath.Join(r.Root, ".git"), r.Git("rev-parse", "--absolute-git-dir"))
	require.Equal(t, fixtureCommitMessage, r.Git("log", "-1", "--format=%s"))
	clone := &Repo{T: t, Root: filepath.Join(t.TempDir(), cloneFolder)}
	out, err := gitCommand("clone", "-q", bare, clone.Root).CombinedOutput()
	require.NoError(t, err, "git clone %s: %s", bare, out)
	require.Equal(t, fixtureCommitMessage, clone.Git("log", "-1", "--format=%s"))
	requireCallerRepositoryUntouched(t, caller, callerGitDir)
	for _, kv := range baseEnv() {
		require.False(t, isGitRepositoryEnv(kv), "dispat would inherit %s", kv)
	}
}

func TestTestProcessGitIgnoresCallerRepositoryEnvironment(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	caller, callerGitDir := poisonWithCallerRepository(t)

	require.NoError(t, scrubGitRepositoryEnv())
	for _, name := range gitRepositoryEnv {
		value, isSet := os.LookupEnv(name)
		require.False(t, isSet, "the test process keeps %s=%s", name, value)
	}
	own := filepath.Join(t.TempDir(), ownRepositoryFolder)
	runRawGit(t, "init", "-q", own)
	require.NoError(t, os.WriteFile(filepath.Join(own, fixtureFileName), []byte(fixtureFileContents), fixtureFileMode))
	runRawGit(t, "-C", own, "add", fixtureFileName)
	runRawGit(t, "-C", own, "-c", "user.email="+fixtureUserEmail, "-c", "user.name="+fixtureUserName,
		"commit", "-q", "-m", fixtureCommitMessage)
	require.Equal(t, fixtureCommitMessage, runRawGit(t, "--git-dir", filepath.Join(own, ".git"), "log", "-1", "--format=%s"))
	requireCallerRepositoryUntouched(t, caller, callerGitDir)
}

// poisonWithCallerRepository sets what a Git hook sets for the rest of the
// test: GIT_DIR, GIT_WORK_TREE and GIT_INDEX_FILE pointing at a new, empty
// repository, the caller's.
func poisonWithCallerRepository(t *testing.T) (caller, callerGitDir string) {
	t.Helper()
	caller = filepath.Join(t.TempDir(), callerRepositoryFolder)
	out, err := gitCommand("init", "-q", caller).CombinedOutput()
	require.NoError(t, err, "git init %s: %s", caller, out)
	callerGitDir = filepath.Join(caller, ".git")
	require.DirExists(t, callerGitDir, "git init %s made no repository of its own", caller)
	t.Setenv("GIT_DIR", callerGitDir)
	t.Setenv("GIT_WORK_TREE", caller)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(callerGitDir, callerIndexFile))
	return caller, callerGitDir
}

func requireCallerRepositoryUntouched(t *testing.T, caller, callerGitDir string) {
	t.Helper()
	out, err := gitCommand("--git-dir", callerGitDir, "rev-parse", "--verify", "-q", "HEAD").CombinedOutput()
	require.Error(t, err, "the caller's repository has a commit: %s", out)
	require.NoFileExists(t, filepath.Join(callerGitDir, callerIndexFile), "something staged in the caller's index")
	require.NoFileExists(t, filepath.Join(caller, fixtureFileName), "something wrote into the caller's work tree")
}

// runRawGit starts git the way most integration tests do, with the test
// process's own environment.
func runRawGit(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	return strings.TrimSpace(string(out))
}

func TestGitRepositoryEnvCoversGitLocalEnvVars(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	require.NoError(t, err)
	for _, name := range strings.Fields(string(out)) {
		if slices.Contains(gitConfigurationEnv, name) {
			continue
		}
		require.Contains(t, gitRepositoryEnv, name, "git %s lists %s as a repository variable", gitVersion(t), name)
	}
}

func gitVersion(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("git", "version").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}
