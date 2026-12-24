// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// classifyParityError is classifyPushError without the failure text of an
// error outside the contract, which names the remote as each strategy spells
// it.
func classifyParityError(err error) string {
	verdict := classifyPushError(err)
	if strings.HasPrefix(verdict, "error: ") {
		return "error"
	}
	return verdict
}

// writeHook installs an executable hook in a repository.
func writeHook(t *testing.T, bare, name, script string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(bare, "hooks", name), []byte(script), 0o755))
}

// reinitReftable replaces the fixture's bare repository with an empty one
// whose refs are a reftable.
func reinitReftable(t *testing.T, bare string) {
	t.Helper()
	require.NoError(t, os.RemoveAll(bare))
	out, err := exec.Command("git", "init", "-q", "--bare", "--ref-format=reftable", bare).CombinedOutput()
	require.NoError(t, err, "git init: %s", out)
}

// writeParityScenario is a write against a repository an operator or another
// process shaped first; both strategies must answer it the same.
type writeParityScenario struct {
	name    string
	prepare func(t *testing.T, f *writeFixture)
	write   func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome)
	want    string
	// restore undoes what would stop the test reading the refs afterwards.
	restore func(t *testing.T, f *writeFixture)
	// wantTransport is the transport's verdict where it cannot know what the
	// direct path knows; empty, it is want.
	wantTransport string
}

func parityPushAnswer(err error) (string, []BranchOutcome) { return classifyParityError(err), nil }

var writeParityScenarios = []writeParityScenario{
	{
		name: "atomic batch a repository does not offer atomic pushes for",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			runGit(t, f.bare, "config", "receive.advertiseAtomic", "false")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushAtomicAdvances(ctx, remote, []BranchAdvance{
				{Branch: "dispat-a", OID: f.third, ExpectedOld: f.first}, {Branch: "dispat-b", OID: f.second},
			}))
		},
		want: "unknown",
	},
	{
		name: "atomic write of one ref a repository does not offer atomic pushes for",
		prepare: func(t *testing.T, f *writeFixture) {
			runGit(t, f.bare, "config", "receive.advertiseAtomic", "false")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushAtomicAdvances(ctx, remote, []BranchAdvance{{Branch: "dispat-a", OID: f.third}}))
		},
		want: "unknown",
	},
	{
		name: "atomic batch a repository offers atomic pushes for",
		prepare: func(t *testing.T, f *writeFixture) {
			runGit(t, f.bare, "config", "receive.advertiseAtomic", "true")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushAtomicAdvances(ctx, remote, []BranchAdvance{
				{Branch: "dispat-a", OID: f.third}, {Branch: "dispat-b", OID: f.second},
			}))
		},
		want: "applied",
	},
	{
		name: "delete of the branch HEAD names",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.first})
			runGit(t, f.bare, "symbolic-ref", "HEAD", "refs/heads/dispat-a")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return deleteAnswer(git.DeleteRemoteBranchesLease(ctx, remote, []BranchLease{
				{Branch: "dispat-a", ExpectedOld: f.first}, {Branch: "dispat-b", ExpectedOld: f.first},
			}))
		},
		want: "applied",
	},
	{
		name: "delete of the branch HEAD names where deleting it is allowed",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			runGit(t, f.bare, "symbolic-ref", "HEAD", "refs/heads/dispat-a")
			runGit(t, f.bare, "config", "receive.denyDeleteCurrent", "ignore")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return deleteAnswer(git.DeleteRemoteBranchesLease(ctx, remote, []BranchLease{{Branch: "dispat-a", ExpectedOld: f.first}}))
		},
		want: "applied",
	},
	{
		name: "advance of a locked ref",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			require.NoError(t, os.WriteFile(filepath.Join(f.bare, "refs", "heads", "dispat-a.lock"), nil, 0o644))
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushAdvance(ctx, remote, f.third, "dispat-a", f.first))
		},
		want: "refused",
	},
	{
		name: "delete of three refs, one locked",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.first, "refs/heads/dispat-c": f.first})
			require.NoError(t, os.WriteFile(filepath.Join(f.bare, "refs", "heads", "dispat-b.lock"), nil, 0o644))
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return deleteAnswer(git.DeleteRemoteBranchesLease(ctx, remote, []BranchLease{
				{Branch: "dispat-a", ExpectedOld: f.first}, {Branch: "dispat-b", ExpectedOld: f.first},
				{Branch: "dispat-c", ExpectedOld: f.first},
			}))
		},
		want: "applied",
	},
	{
		name: "write the reference-transaction hook vetoes",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			writeHook(t, f.bare, "reference-transaction", "#!/bin/sh\ncat >/dev/null\n[ \"$1\" = prepared ] && exit 1\nexit 0\n")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushAdvance(ctx, remote, f.third, "dispat-a", f.first))
		},
		// The hook sends the write to the transport, and receive-pack dies
		// when the hook aborts, so neither can tell whether the ref moved.
		want: "unknown",
	},
	{
		name: "advance of a packed ref",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.second})
			runGit(t, f.bare, "pack-refs", "--all")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushAtomicAdvances(ctx, remote, []BranchAdvance{
				{Branch: "dispat-a", OID: f.third, ExpectedOld: f.first}, {Branch: "dispat-b", OID: f.third, ExpectedOld: f.second},
			}))
		},
		want: "applied",
	},
	{
		name: "delete of a packed ref",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.second})
			runGit(t, f.bare, "pack-refs", "--all")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return deleteAnswer(git.DeleteRemoteBranchesLease(ctx, remote, []BranchLease{
				{Branch: "dispat-a", ExpectedOld: f.first}, {Branch: "dispat-b", ExpectedOld: f.first},
			}))
		},
		want: "applied",
	},
	{
		name:    "writes to a reftable repository",
		prepare: func(t *testing.T, f *writeFixture) { reinitReftable(t, f.bare) },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			if err := git.PushCreate(ctx, remote, f.second, "dispat-a"); err != nil {
				return parityPushAnswer(err)
			}
			if err := git.PushAdvance(ctx, remote, f.third, "dispat-a", f.first); err == nil {
				return "a lost lease was applied", nil
			}
			return parityPushAnswer(git.PushAdvance(ctx, remote, f.third, "dispat-a", f.second))
		},
		want: "applied",
	},
	{
		name: "write whose objects the repository cannot store",
		prepare: func(t *testing.T, f *writeFixture) {
			blob := strings.TrimSpace(runGit(t, f.root, "rev-parse", f.third+":payload/nested/file.txt"))
			fanout := filepath.Join(f.bare, "objects", blob[:2])
			require.NoError(t, os.RemoveAll(fanout))
			require.NoError(t, os.WriteFile(fanout, nil, 0o644))
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushCreate(ctx, remote, f.third, "dispat-a"))
		},
		restore: func(t *testing.T, f *writeFixture) {
			blob := strings.TrimSpace(runGit(t, f.root, "rev-parse", f.third+":payload/nested/file.txt"))
			require.NoError(t, os.Remove(filepath.Join(f.bare, "objects", blob[:2])))
		},
		want: "refused",
	},
	{
		name: "write from a checkout whose pre-push hook refuses it",
		prepare: func(t *testing.T, f *writeFixture) {
			writeHook(t, filepath.Join(f.root, ".git"), "pre-push", "#!/bin/sh\nexit 1\n")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushCreate(ctx, remote, f.third, "dispat-a"))
		},
	},
	{
		name: "delete from a checkout whose hooks path holds a pre-push hook",
		prepare: func(t *testing.T, f *writeFixture) {
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			folder := filepath.Join(f.root, "checkout-hooks")
			require.NoError(t, os.MkdirAll(folder, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(folder, "pre-push"), []byte("#!/bin/sh\nexit 1\n"), 0o755))
			runGit(t, f.root, "config", "core.hooksPath", folder)
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return deleteAnswer(git.DeleteRemoteBranchesLease(ctx, remote, []BranchLease{{Branch: "dispat-a", ExpectedOld: f.first}}))
		},
	},
	{
		name: "write with a hooks path only git expands",
		prepare: func(t *testing.T, f *writeFixture) {
			runGit(t, f.bare, "config", "core.hooksPath", "~dispat-no-such-user/hooks")
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return parityPushAnswer(git.PushCreate(ctx, remote, f.third, "dispat-a"))
		},
		restore: func(t *testing.T, f *writeFixture) {
			runGit(t, f.bare, "config", "--unset", "core.hooksPath")
		},
	},
}

// labelRefs names each ref's object as the fixture's commit it is, so the
// refs of two fixtures, whose commits differ in time, compare.
func labelRefs(f *writeFixture, refs map[string]string) map[string]string {
	labels := map[string]string{f.first: "first", f.second: "second", f.third: "third"}
	labelled := make(map[string]string, len(refs))
	for ref, oid := range refs {
		labelled[ref] = labels[oid]
	}
	return labelled
}

// TestLocalRemoteWriteEdgesAnswerAsTheTransport: a write against a repository
// with a setting, a lock, a hook or a ref storage the plain contract tests do
// not use answers the same verdict, outcomes and refs whichever way the
// repository is named, whether the direct path writes it or hands it over.
func TestLocalRemoteWriteEdgesAnswerAsTheTransport(t *testing.T) {
	for _, scenario := range writeParityScenarios {
		t.Run(scenario.name, func(t *testing.T) {
			type answer struct {
				verdict  string
				outcomes []BranchOutcome
				refs     map[string]string
			}
			answers := map[string]answer{}
			for _, strategy := range remoteStrategies {
				f := newWriteFixture(t)
				scenario.prepare(t, f)
				git, _ := newLoggedGitx(f.root)
				verdict, outcomes := scenario.write(t.Context(), git, strategy.address(f.bare), f)
				git.CloseLocalRemotes()
				if scenario.restore != nil {
					scenario.restore(t, f)
				}
				answers[strategy.name] = answer{verdict: verdict, outcomes: outcomes, refs: labelRefs(f, f.refs(t))}
				runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
			}
			if scenario.wantTransport != "" {
				assert.Equal(t, scenario.wantTransport, answers["transport"].verdict)
				transport := answers["transport"]
				transport.verdict = answers["local"].verdict
				answers["transport"] = transport
			}
			assert.Equal(t, answers["transport"], answers["local"])
			if scenario.want != "" {
				assert.Equal(t, scenario.want, answers["local"].verdict)
			}
		})
	}
}

// TestLocalRemoteWarnsOncePerReason: a reason an operator stated is warned
// about the first time it sends an operation to the transport and logged at
// debug after that, however the reasons of later operations alternate.
func TestLocalRemoteWarnsOncePerReason(t *testing.T) {
	f := newWriteFixture(t)
	runGit(t, f.bare, "config", "receive.advertiseAtomic", "false")
	writeHook(t, f.bare, "pre-receive", "#!/bin/sh\nexit 0\n")
	git, log := newLoggedGitx(f.root)
	const writesCount = 6
	for i := range writesCount {
		branch := fmt.Sprintf("dispat-%d", i)
		if i%2 == 0 {
			require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, branch))
			continue
		}
		_ = git.PushAtomicAdvances(t.Context(), f.bare, []BranchAdvance{{Branch: branch, OID: f.first}})
	}
	assert.Equal(t, 2, strings.Count(log.String(), `"level":"warn"`), log.String())
	assert.Equal(t, writesCount, strings.Count(log.String(), localRemoteFallbackMessage), log.String())
	assert.Contains(t, log.String(), localRemoteAtomicReason)
	assert.Contains(t, log.String(), fmt.Sprintf(localRemoteHookReasonFormat, "pre-receive"))
	git.CloseLocalRemotes()
}

// TestLocalRemoteNamesWhoSetsASetting: a setting of the repository's own
// configuration is named as the repository's; one from any other scope names
// that scope, so an operator looks in the right file.
func TestLocalRemoteNamesWhoSetsASetting(t *testing.T) {
	values := settingValues{
		"receive.denynonfastforwards": {value: "true", scope: localRemoteLocalScope},
		"transfer.fsckobjects":        {value: "true", scope: "global"},
	}
	assert.Equal(t, localRemoteRepositorySubject, values.describeSetter("receive.denynonfastforwards"))
	assert.Equal(t, "the global git configuration", values.describeSetter("transfer.fsckobjects"))
}

// TestLocalRemoteFollowsWhatTheCheckoutStatesMidRun: an address rewrite of
// the checkout, each value of one stated several times, and a protocol policy
// only git applies send the next operation to the transport, though the
// remote was judged local before they were stated.
func TestLocalRemoteFollowsWhatTheCheckoutStatesMidRun(t *testing.T) {
	cases := map[string]func(t *testing.T, f *localRemoteFixture){
		"insteadOf": func(t *testing.T, f *localRemoteFixture) {
			runGit(t, f.root, "config", "url.file://"+f.bare+".insteadOf", f.bare)
		},
		"insteadOf stated several times": func(t *testing.T, f *localRemoteFixture) {
			name := "url.file://" + f.bare + ".insteadOf"
			for _, value := range []string{"/elsewhere", f.bare, "/nowhere"} {
				runGit(t, f.root, "config", "--add", name, value)
			}
		},
		"protocol.file.allow": func(t *testing.T, f *localRemoteFixture) {
			runGit(t, f.root, "config", "protocol.file.allow", "always")
		},
		"GIT_ALLOW_PROTOCOL": func(t *testing.T, _ *localRemoteFixture) { t.Setenv("GIT_ALLOW_PROTOCOL", "file") },
	}
	for name, state := range cases {
		t.Run(name, func(t *testing.T) {
			f := newLocalRemoteFixture(t)
			git, log := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()
			_, err := git.ListRemoteHeadsExact(t.Context(), f.bare, []string{"other"})
			require.NoError(t, err)
			log.requireNoTransport(t)

			state(t, f)
			_, err = git.ListRemoteHeadsExact(t.Context(), f.bare, []string{"other"})
			require.NoError(t, err)
			assert.Equal(t, 1, log.countVerb("ls-remote"), log.String())
			assert.Contains(t, log.String(), localRemoteFallbackMessage)
		})
	}
}

// TestLocalRemoteWriteFollowsAPrePushHookMovedMidRun: a core.hooksPath the
// checkout states after its first write moves the pre-push hook; the next
// write finds it there and goes to git push.
func TestLocalRemoteWriteFollowsAPrePushHookMovedMidRun(t *testing.T) {
	f := newWriteFixture(t)
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-a"))
	log.requireNoTransport(t)

	folder := filepath.Join(f.root, "moved-hooks")
	require.NoError(t, os.MkdirAll(folder, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "pre-push"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
	runGit(t, f.root, "config", "core.hooksPath", folder)
	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.second, "dispat-b"))
	assert.Equal(t, 1, log.countVerb("push"), log.String())
	assert.Contains(t, log.String(), localRemotePrePushReason)
}

// TestLocalRemoteJudgementOfAnotherUsersRepository: a repository owned by
// another user is reached through the transport, which applies git's
// safe.directory check that a direct read would skip.
func TestLocalRemoteJudgementOfAnotherUsersRepository(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() != 0 {
		t.Skip("changing a repository's owner needs root")
	}
	f := newLocalRemoteFixture(t)
	const nobody = 65534
	require.NoError(t, filepath.Walk(f.bare, func(path string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(path, nobody, nobody)
	}))
	git, log := newLoggedGitx(f.root)
	_, isLocal := git.resolveRemote(t.Context(), f.bare).(*localRepositoryRemote)
	assert.False(t, isLocal)
	assert.Contains(t, log.String(), localRemoteOwnerReason)
}

// TestLocalRemoteJudgementUnderAnEndedContextIsNotKept: a judgement made while
// the caller's context had ended answers that call only; the next call with a
// live context judges the repository again and reads it in place.
func TestLocalRemoteJudgementUnderAnEndedContextIsNotKept(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	_ = git.resolveRemote(ended, f.bare)
	_, isLocal := git.resolveRemote(t.Context(), f.bare).(*localRepositoryRemote)
	assert.True(t, isLocal, log.String())
}

// TestLocalRemoteJudgementUnderGitNamespace: a process with GIT_NAMESPACE
// set reaches the repository through the transport, which applies it.
func TestLocalRemoteJudgementUnderGitNamespace(t *testing.T) {
	f := newLocalRemoteFixture(t)
	t.Setenv("GIT_NAMESPACE", "dispat")
	git, _ := newLoggedGitx(f.root)
	_, isLocal := git.resolveRemote(t.Context(), f.bare).(*localRepositoryRemote)
	assert.False(t, isLocal)
}

// TestLocalRemoteWritesFromAnotherProcessesGitDir: GIT_DIR naming another
// repository, set for this process, reaches neither the repository's git nor
// the checkout's: a write lands in the repository it names.
func TestLocalRemoteWritesFromAnotherProcessesGitDir(t *testing.T) {
	f := newWriteFixture(t)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
	out, err := exec.Command("git", "init", "-q", "--bare", elsewhere).CombinedOutput()
	require.NoError(t, err, "git init: %s", out)
	t.Setenv("GIT_DIR", filepath.Join(f.root, ".git"))
	git, log := newLoggedGitx(f.root)
	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.third, "dispat-a"))
	log.requireNoTransport(t)
	git.CloseLocalRemotes()
	t.Setenv("GIT_DIR", "")
	require.NoError(t, os.Unsetenv("GIT_DIR"))
	assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.third}, f.refs(t))
	assert.Empty(t, strings.TrimSpace(runGit(t, elsewhere, "for-each-ref")))
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}

// TestLocalRemoteWriteWhoseAcknowledgementIsLostIsUnknown: a transaction git
// committed but whose acknowledgement never arrived answers unknown, never
// applied or refused, and the ref it moved stays moved. The hook that kills
// the session is installed once the write was let in place, since a
// repository with such a hook is otherwise written by the transport.
func TestLocalRemoteWriteWhoseAcknowledgementIsLostIsUnknown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
	git, log := newLoggedGitx(f.root)
	localRemoteOf(t, git, f.bare).session.onStep = func(step string, _ *os.Process) {
		if step == refTransactionStartStep {
			writeHook(t, f.bare, "reference-transaction",
				"#!/bin/sh\ncat >/dev/null\n[ \"$1\" = committed ] && kill -9 $PPID\nexit 0\n")
		}
	}

	err := git.PushAdvance(t.Context(), f.bare, f.third, "dispat-a", f.first)
	assert.Equal(t, "unknown", classifyPushError(err), "%v", err)
	assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.third}, f.refs(t))
	log.requireNoTransport(t)
	git.CloseLocalRemotes()
}

// TestLocalRemoteConcurrentWriters: writers sharing one handle, and a second
// handle on the same repository, each move their own branch; every write is
// applied once and the repository stays whole.
func TestLocalRemoteConcurrentWriters(t *testing.T) {
	f := newWriteFixture(t)
	const writersCount = 4
	handles := []*LocalGitx{}
	for range 2 {
		git, _ := newLoggedGitx(f.root)
		handles = append(handles, git)
	}
	var wait sync.WaitGroup
	errs := make(chan error, writersCount*len(handles))
	for h, git := range handles {
		for w := range writersCount {
			wait.Go(func() {
				branch := fmt.Sprintf("dispat-%d-%d", h, w)
				if err := git.PushCreate(t.Context(), f.bare, f.second, branch); err != nil {
					errs <- err
					return
				}
				errs <- git.PushAdvance(t.Context(), f.bare, f.third, branch, f.second)
			})
		}
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	refs := f.refs(t)
	assert.Len(t, refs, writersCount*len(handles))
	for _, oid := range refs {
		assert.Equal(t, f.third, oid)
	}
	for _, git := range handles {
		git.CloseLocalRemotes()
	}
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}

// TestLocalRemoteSessionIdleTimerRacesAWrite: an idle timeout shorter than a
// write ends the process between writes, never under one.
func TestLocalRemoteSessionIdleTimerRacesAWrite(t *testing.T) {
	f := newWriteFixture(t)
	git, _ := newLoggedGitx(f.root)
	local := localRemoteOf(t, git, f.bare)
	local.session.idleTimeout = time.Millisecond
	const writesCount = 12
	for i := range writesCount {
		oid := f.second
		if i%2 == 1 {
			oid = f.third
		}
		previous := f.third
		if i%2 == 1 {
			previous = f.second
		}
		if i == 0 {
			require.NoError(t, git.PushCreate(t.Context(), f.bare, oid, "dispat-a"))
			continue
		}
		require.NoError(t, git.PushAdvance(t.Context(), f.bare, oid, "dispat-a", previous), "write %d", i)
	}
	git.CloseLocalRemotes()
	assert.Nil(t, local.session.process)
}

// TestRefTransactionSessionStopsWaitingWithItsCaller: a caller waiting behind
// another transaction stops when its context ends, and is told its step was
// not sent, so it moved nothing.
func TestRefTransactionSessionStopsWaitingWithItsCaller(t *testing.T) {
	session := newRefTransactionSession(&LocalGitx{Dir: t.TempDir()}, zerolog.Nop())
	session.gate <- struct{}{}
	defer session.leave()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	result := session.apply(ctx, []string{"create refs/heads/x 0000000000000000000000000000000000000001"})
	assert.Less(t, time.Since(started), 5*time.Second)
	assert.Equal(t, refTransactionNotPrepared, result.outcome)
	assert.ErrorIs(t, result.reason, errRefTransactionStepNotSent)
	assert.Nil(t, session.process)
}

// TestBoundedErrorTextKeepsTheLastBytes: git's reason for a failure is at the
// end of what it wrote, so that is what is kept.
func TestBoundedErrorTextKeepsTheLastBytes(t *testing.T) {
	text := &boundedErrorText{maxBytes: 8}
	_, _ = text.Write([]byte("trace trace trace "))
	_, _ = text.Write([]byte("fatal"))
	assert.Equal(t, "ce fatal", text.String())
	_, _ = text.Write([]byte("0123456789"))
	assert.Equal(t, "23456789", text.String())
}

// listingParityScenario is a repository shape the plain listing tests do not
// use; both strategies must list it the same.
type listingParityScenario struct {
	name    string
	prepare func(t *testing.T, f *localRemoteFixture)
}

var listingParityScenarios = []listingParityScenario{
	{name: "empty repository", prepare: func(t *testing.T, f *localRemoteFixture) {
		require.NoError(t, os.RemoveAll(f.bare))
		out, err := exec.Command("git", "init", "-q", "--bare", f.bare).CombinedOutput()
		require.NoError(t, err, "git init: %s", out)
	}},
	{name: "dangling symbolic ref", prepare: func(t *testing.T, f *localRemoteFixture) {
		runGit(t, f.bare, "symbolic-ref", "refs/heads/dangling", "refs/heads/nowhere")
	}},
	{name: "packed refs", prepare: func(t *testing.T, f *localRemoteFixture) {
		runGit(t, f.bare, "pack-refs", "--all")
		runGit(t, f.bare, "update-ref", "refs/heads/other", f.first)
	}},
	{name: "reftable", prepare: func(t *testing.T, f *localRemoteFixture) {
		reinitReftable(t, f.bare)
		runGit(t, f.root, "push", "-q", f.bare, f.first+":refs/heads/dispat-a", f.second+":refs/heads/other")
	}},
	{name: "hidden refs", prepare: func(t *testing.T, f *localRemoteFixture) {
		runGit(t, f.bare, "config", "uploadpack.hideRefs", "refs/heads/dispat-a")
	}},
}

// TestLocalRemoteListingEdgesAnswerAsLsRemote: listings of an empty
// repository, a dangling symbolic ref, packed refs, a reftable and hidden
// refs answer the same whichever way the repository is named, and a glob the
// direct path does not match is listed by the transport.
func TestLocalRemoteListingEdgesAnswerAsLsRemote(t *testing.T) {
	patterns := []string{"refs/heads/*", "refs/heads/dispat-[ab]", "refs/heads/d?ngling"}
	exact := [][]string{{"dispat-a"}, {"dangling"}, {"other", "absent"}}
	for _, scenario := range listingParityScenarios {
		t.Run(scenario.name, func(t *testing.T) {
			f := newLocalRemoteFixture(t)
			scenario.prepare(t, f)
			answers := map[string][]listingAnswer{}
			for _, strategy := range remoteStrategies {
				git, _ := newLoggedGitx(f.root)
				remote := strategy.address(f.bare)
				for _, pattern := range patterns {
					heads, err := git.ListRemoteHeads(t.Context(), remote, pattern)
					answers[strategy.name] = append(answers[strategy.name], newListingAnswer(heads, err, remote))
				}
				for _, branches := range exact {
					heads, err := git.ListRemoteHeadsExact(t.Context(), remote, branches)
					answers[strategy.name] = append(answers[strategy.name], newListingAnswer(heads, err, remote))
				}
			}
			assert.Equal(t, answers["transport"], answers["local"])
		})
	}
}

// fetchParityScenario is a fetch from a repository, or into a checkout, the
// plain fetch tests do not use; both strategies must leave the same refs and
// fail the same fetches.
type fetchParityScenario struct {
	name     string
	prepare  func(t *testing.T, f *fetchFixture)
	branches []string
	isError  bool
}

var fetchParityScenarios = []fetchParityScenario{
	{name: "hidden ref", branches: []string{"dispat-a", "dispat-b"}, isError: true, prepare: func(t *testing.T, f *fetchFixture) {
		runGit(t, f.bare, "config", "uploadpack.hideRefs", "refs/heads/dispat-b")
	}},
	{name: "closure over the unpack limit", branches: []string{"dispat-a"}, prepare: func(t *testing.T, f *fetchFixture) {
		runGit(t, f.checkout, "config", "fetch.unpackLimit", "2")
	}},
	{name: "packed source objects", branches: []string{"dispat-a", "dispat-b"}, prepare: func(t *testing.T, f *fetchFixture) {
		runGit(t, f.bare, "repack", "-adq")
	}},
	{name: "corrupt packed source object", branches: []string{"dispat-a"}, isError: true, prepare: func(t *testing.T, f *fetchFixture) {
		runGit(t, f.bare, "repack", "-adq")
		packs, err := filepath.Glob(filepath.Join(f.bare, "objects", "pack", "*.pack"))
		require.NoError(t, err)
		require.Len(t, packs, 1)
		require.NoError(t, os.Chmod(packs[0], 0o644))
		content, err := os.ReadFile(packs[0])
		require.NoError(t, err)
		for i := len(content) / 3; i < len(content)*2/3; i++ {
			content[i] ^= 0xff
		}
		require.NoError(t, os.WriteFile(packs[0], content, 0o644))
	}},
	{name: "object format mismatch", branches: []string{"dispat-a"}, isError: true, prepare: func(t *testing.T, f *fetchFixture) {
		require.NoError(t, os.RemoveAll(f.checkout))
		out, err := exec.Command("git", "init", "-q", "--object-format=sha256", f.checkout).CombinedOutput()
		require.NoError(t, err, "git init: %s", out)
	}},
	{name: "linked worktree checkout", branches: []string{"dispat-a"}, prepare: func(t *testing.T, f *fetchFixture) {
		runGit(t, f.checkout, "-c", "user.name=dispat", "-c", "user.email=dispat@example.invalid",
			"commit", "-q", "--allow-empty", "-m", "base")
		linked := filepath.Join(t.TempDir(), "linked")
		runGit(t, f.checkout, "worktree", "add", "-q", "-b", "linked", linked)
		f.checkout = linked
	}},
}

// TestLocalRemoteFetchEdgesLeaveWhatAFetchLeaves: a fetch of a hidden ref, of
// a closure over the checkout's unpack limit, of packed objects, into a
// checkout of another object format, or into a linked worktree sets the same
// transport refs, or fails, as a fetch over file://.
func TestLocalRemoteFetchEdgesLeaveWhatAFetchLeaves(t *testing.T) {
	for _, scenario := range fetchParityScenarios {
		t.Run(scenario.name, func(t *testing.T) {
			type answer struct {
				refs    map[string]string
				isError bool
			}
			answers := map[string]answer{}
			for _, strategy := range remoteStrategies {
				f := newFetchFixture(t)
				scenario.prepare(t, f)
				git, _ := newFetchingGitx(f.checkout)
				err := git.FetchRefs(t.Context(), strategy.address(f.bare), scenario.branches)
				git.CloseLocalRemotes()
				git.CloseObjectReader()
				answers[strategy.name] = answer{refs: labelRefs(f.writeFixture, readRefMap(t, f.checkout, TransportRefPrefix)),
					isError: err != nil}
				if err == nil {
					runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
				}
			}
			assert.Equal(t, answers["transport"], answers["local"])
			assert.Equal(t, scenario.isError, answers["local"].isError)
		})
	}
}

// TestLocalRemoteRacingWritersOfOneRef: two handles advancing one ref from
// the same lease at once: exactly one is applied and the other loses its
// lease.
func TestLocalRemoteRacingWritersOfOneRef(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
	targets := []string{f.second, f.third}
	verdicts := make([]string, len(targets))
	var wait sync.WaitGroup
	for i, target := range targets {
		git, _ := newLoggedGitx(f.root)
		wait.Go(func() {
			verdicts[i] = classifyPushError(git.PushAdvance(t.Context(), f.bare, target, "dispat-a", f.first))
			git.CloseLocalRemotes()
		})
	}
	wait.Wait()
	assert.ElementsMatch(t, []string{"applied", "lease"}, verdicts)
	winner := targets[slices.Index(verdicts, "applied")]
	assert.Equal(t, map[string]string{"refs/heads/dispat-a": winner}, f.refs(t))
}

// TestLocalRemoteDeleteSetsAsideARefMovedAtPrepare: a ref another writer
// moves while a batch delete is prepared is answered stale, and the others
// are deleted by the retried batch.
func TestLocalRemoteDeleteSetsAsideARefMovedAtPrepare(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.first, "refs/heads/dispat-c": f.first,
		"refs/heads/dispat-keep": f.second})
	git, _ := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	isMoved := false
	local.session.onStep = func(step string, _ *os.Process) {
		if step == refTransactionPrepareStep && !isMoved {
			isMoved = true
			runGit(t, f.bare, "update-ref", "refs/heads/dispat-b", f.second)
		}
	}
	outcomes, err := git.DeleteRemoteBranchesLease(t.Context(), f.bare, []BranchLease{
		{Branch: "dispat-a", ExpectedOld: f.first}, {Branch: "dispat-b", ExpectedOld: f.first},
		{Branch: "dispat-c", ExpectedOld: f.first},
	})
	require.NoError(t, err)
	assert.Equal(t, []BranchOutcome{{Branch: "dispat-a", Result: BranchDeleted}, {Branch: "dispat-b", Result: BranchStale},
		{Branch: "dispat-c", Result: BranchDeleted}}, outcomes)
	assert.Equal(t, map[string]string{"refs/heads/dispat-b": f.second, "refs/heads/dispat-keep": f.second}, f.refs(t))
}

// TestLocalRemoteDeleteWhoseSessionDiesAfterPrepareIsUnknown: a batch delete
// whose process dies once the transaction was prepared answers every ref
// unknown, never deleted or refused.
func TestLocalRemoteDeleteWhoseSessionDiesAfterPrepareIsUnknown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.first})
	git, _ := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	local.session.onStep = func(step string, process *os.Process) {
		if step == refTransactionCommitStep {
			_ = process.Signal(syscall.SIGKILL)
			for process.Signal(syscall.Signal(0)) == nil {
				time.Sleep(time.Millisecond)
			}
		}
	}
	outcomes, err := git.DeleteRemoteBranchesLease(t.Context(), f.bare, []BranchLease{
		{Branch: "dispat-a", ExpectedOld: f.first}, {Branch: "dispat-b", ExpectedOld: f.first},
	})
	require.NoError(t, err)
	assert.Equal(t, []BranchOutcome{{Branch: "dispat-a", Result: BranchUnknown}, {Branch: "dispat-b", Result: BranchUnknown}},
		outcomes)
}
