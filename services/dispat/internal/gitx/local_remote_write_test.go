// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeFixture is a checkout holding three commits and an empty bare
// repository; the third commit carries a tree and a blob the repository
// lacks, so a write has objects to copy.
type writeFixture struct {
	root, bare           string
	first, second, third string
}

func newWriteFixture(t *testing.T) *writeFixture {
	t.Helper()
	f := newTransportFixture(t)
	require.NoError(t, os.MkdirAll(filepath.Join(f.root, "payload", "nested"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "payload", "nested", "file.txt"), []byte("third\n"), 0o644))
	runGit(t, f.root, "add", ".")
	runGit(t, f.root, "commit", "-q", "-m", "third")
	return &writeFixture{root: f.root, bare: f.bare, first: f.first, second: f.second,
		third: strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))}
}

// seed points refs of the bare repository at objects of the checkout, with
// git's own push, before the operation under test.
func (f *writeFixture) seed(t *testing.T, refs map[string]string) {
	t.Helper()
	for ref, oid := range refs {
		runGit(t, f.root, "push", "-q", "-f", f.bare, oid+":"+ref)
	}
}

// refs is every branch of the bare repository with its object.
func (f *writeFixture) refs(t *testing.T) map[string]string {
	t.Helper()
	refs := map[string]string{}
	for line := range strings.Lines(runGit(t, f.bare, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads/")) {
		ref, oid, _ := strings.Cut(strings.TrimSpace(line), " ")
		refs[ref] = oid
	}
	return refs
}

// classifyPushError is the contract's reading of a push's answer.
func classifyPushError(err error) string {
	switch {
	case err == nil:
		return "applied"
	case errors.Is(err, ErrLeaseRejected):
		return "lease"
	case errors.Is(err, ErrRemoteRefused):
		return "refused"
	case errors.Is(err, ErrPushUnknown):
		return "unknown"
	}
	return "error: " + err.Error()
}

// writeScenario is one write and what the contract says it answers.
type writeScenario struct {
	name     string
	seed     func(f *writeFixture) map[string]string
	write    func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome)
	want     string
	wantRefs func(f *writeFixture) map[string]string
	// isHandedOver is a write the direct path leaves to the transport.
	isHandedOver bool
}

func pushAnswer(err error) (string, []BranchOutcome) { return classifyPushError(err), nil }

func deleteAnswer(outcomes []BranchOutcome, err error) (string, []BranchOutcome) {
	if err != nil {
		return classifyPushError(err), nil
	}
	return "applied", outcomes
}

var writeScenarios = []writeScenario{
	{
		name: "create",
		seed: func(*writeFixture) map[string]string { return nil },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushCreate(ctx, remote, f.third, "dispat-a"))
		},
		want:     "applied",
		wantRefs: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.third} },
	},
	{
		name: "create over an existing ref",
		seed: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushCreate(ctx, remote, f.third, "dispat-a"))
		},
		want:     "lease",
		wantRefs: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
	},
	{
		name: "create of a ref already at the object",
		seed: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushCreate(ctx, remote, f.first, "dispat-a"))
		},
		want:     "applied",
		wantRefs: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
	},
	{
		name: "advance",
		seed: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushAdvance(ctx, remote, f.third, "dispat-a", f.first))
		},
		want:     "applied",
		wantRefs: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.third} },
	},
	{
		name: "advance with a lost lease",
		seed: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushAdvance(ctx, remote, f.third, "dispat-a", f.second))
		},
		want:     "lease",
		wantRefs: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
	},
	{
		name: "advance of an absent ref",
		seed: func(*writeFixture) map[string]string { return nil },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushAdvance(ctx, remote, f.third, "dispat-a", f.second))
		},
		want:     "lease",
		wantRefs: func(*writeFixture) map[string]string { return map[string]string{} },
	},
	{
		name: "advance of a ref already at the object is not lease-checked",
		seed: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.second} },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushAdvance(ctx, remote, f.second, "dispat-a", f.first))
		},
		want:     "applied",
		wantRefs: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.second} },
	},
	{
		name: "atomic batch",
		seed: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushAtomicAdvances(ctx, remote, []BranchAdvance{
				{Branch: "dispat-a", OID: f.third, ExpectedOld: f.first},
				{Branch: "dispat-b", OID: f.second},
				{Branch: "dispat-c", OID: f.third},
			}))
		},
		want: "applied",
		wantRefs: func(f *writeFixture) map[string]string {
			return map[string]string{"refs/heads/dispat-a": f.third, "refs/heads/dispat-b": f.second, "refs/heads/dispat-c": f.third}
		},
	},
	{
		name: "atomic batch with one stale ref moves nothing",
		seed: func(f *writeFixture) map[string]string {
			return map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.first}
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushAtomicAdvances(ctx, remote, []BranchAdvance{
				{Branch: "dispat-a", OID: f.third, ExpectedOld: f.first},
				{Branch: "dispat-b", OID: f.third, ExpectedOld: f.second},
				{Branch: "dispat-c", OID: f.third},
			}))
		},
		want: "lease",
		wantRefs: func(f *writeFixture) map[string]string {
			return map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.first}
		},
	},
	{
		name: "atomic creation over an occupied ref moves nothing",
		seed: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-b": f.first} },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return pushAnswer(git.PushCreateAtomic(ctx, remote, []CreateRef{
				{Branch: "dispat-a", OID: f.third}, {Branch: "dispat-b", OID: f.third},
			}))
		},
		want:     "lease",
		wantRefs: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-b": f.first} },
	},
	{
		name: "delete with leases",
		seed: func(f *writeFixture) map[string]string {
			return map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.second, "refs/heads/dispat-c": f.third}
		},
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return deleteAnswer(git.DeleteRemoteBranchesLease(ctx, remote, []BranchLease{
				{Branch: "dispat-a", ExpectedOld: f.first},
				{Branch: "dispat-b", ExpectedOld: f.first},
				{Branch: "dispat-absent", ExpectedOld: f.first},
				{Branch: "dispat-c", ExpectedOld: f.third},
			}))
		},
		want:     "applied",
		wantRefs: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-b": f.second} },
	},
	{
		name: "delete without a lease",
		seed: func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
		write: func(ctx context.Context, git *LocalGitx, remote string, f *writeFixture) (string, []BranchOutcome) {
			return deleteAnswer(git.DeleteRemoteBranchesLease(ctx, remote, []BranchLease{
				{Branch: "dispat-a"}, {Branch: "dispat-absent"},
			}))
		},
		want:         "applied",
		wantRefs:     func(f *writeFixture) map[string]string { return map[string]string{"refs/heads/dispat-a": f.first} },
		isHandedOver: true,
	},
}

// TestLocalRemoteWritesAnswerAsTheTransport: every write of the contract
// answers the same sentinel, the same per-ref outcomes and leaves the same
// refs whether the repository is named by a file:// URL, which `git push`
// reaches, or by its path, which is written in place without push or
// receive-pack.
func TestLocalRemoteWritesAnswerAsTheTransport(t *testing.T) {
	for _, scenario := range writeScenarios {
		t.Run(scenario.name, func(t *testing.T) {
			type answer struct {
				verdict  string
				outcomes []BranchOutcome
				refs     map[string]string
			}
			answers := map[string]answer{}
			for _, strategy := range remoteStrategies {
				f := newWriteFixture(t)
				f.seed(t, scenario.seed(f))
				git, log := newLoggedGitx(f.root)
				verdict, outcomes := scenario.write(t.Context(), git, strategy.address(f.bare), f)
				git.CloseLocalRemotes()
				assert.Equal(t, scenario.want, verdict, strategy.name)
				assert.Equal(t, scenario.wantRefs(f), f.refs(t), strategy.name)
				if strategy.isDirect && !scenario.isHandedOver {
					log.requireNoTransport(t)
				}
				answers[strategy.name] = answer{verdict: verdict, outcomes: outcomes, refs: nil}
				runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
			}
			assert.Equal(t, answers["transport"], answers["local"])
		})
	}
}

// localRemoteOf is the direct strategy a handle chose for a repository.
func localRemoteOf(t *testing.T, git *LocalGitx, bare string) *localRepositoryRemote {
	t.Helper()
	local, isLocal := git.resolveRemote(t.Context(), bare).(*localRepositoryRemote)
	require.True(t, isLocal, "the repository was not judged local")
	return local
}

// TestLocalRemoteWriteRefusesACorruptObject: an object of this checkout whose
// content does not hash to its name is refused before anything is written,
// as the receiving side of a push refuses it, and no ref moves.
func TestLocalRemoteWriteRefusesACorruptObject(t *testing.T) {
	f := newWriteFixture(t)
	git, _ := newLoggedGitx(f.root)
	blob := strings.TrimSpace(runGit(t, f.root, "rev-parse", f.third+":payload/nested/file.txt"))
	other := writeLooseBlob(t, f.root, "something else\n")
	looseFile := func(oid string) string { return filepath.Join(f.root, ".git", "objects", oid[:2], oid[2:]) }
	content, err := os.ReadFile(looseFile(other))
	require.NoError(t, err)
	require.NoError(t, os.Chmod(looseFile(blob), 0o644))
	require.NoError(t, os.WriteFile(looseFile(blob), content, 0o644))

	err = git.PushCreate(t.Context(), f.bare, f.third, "dispat-a")
	require.ErrorIs(t, err, ErrRemoteRefused)
	assert.Contains(t, err.Error(), "does not hash to its name")
	assert.Empty(t, f.refs(t))
	assert.Error(t, exec.Command("git", "-C", f.bare, "cat-file", "-e", blob).Run(), "the corrupt object was not copied")
	git.CloseLocalRemotes()
}

func writeLooseBlob(t *testing.T, dir, content string) string {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader(content)
	out, err := cmd.Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

// TestLocalRemoteWriteLeavesALargeClosureToTheTransport: a closure past the
// copy's ceilings, 1024 objects or 8 MiB, with no unpack limit stated, is
// pushed by git, which streams a pack, and the outcome is the same. The
// ceilings are found before anything is written.
func TestLocalRemoteWriteLeavesALargeClosureToTheTransport(t *testing.T) {
	cases := map[string]func(t *testing.T, root string){
		"objects": func(t *testing.T, root string) {
			folder := filepath.Join(root, "many")
			require.NoError(t, os.MkdirAll(folder, 0o755))
			for i := range localObjectCopyMaximumCount + 1 {
				require.NoError(t, os.WriteFile(filepath.Join(folder, fmt.Sprintf("f%d", i)), []byte(fmt.Sprint(i)), 0o644))
			}
		},
		"bytes": func(t *testing.T, root string) {
			require.NoError(t, os.WriteFile(filepath.Join(root, "large.bin"),
				bytes.Repeat([]byte("x"), localObjectCopyMaximumBytes+1), 0o644))
		},
	}
	for name, grow := range cases {
		t.Run(name, func(t *testing.T) {
			f := newWriteFixture(t)
			grow(t, f.root)
			runGit(t, f.root, "add", ".")
			runGit(t, f.root, "commit", "-q", "-m", "large")
			tip := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
			git, log := newLoggedGitx(f.root)

			require.NoError(t, git.PushCreate(t.Context(), f.bare, tip, "dispat-a"))
			assert.Equal(t, map[string]string{"refs/heads/dispat-a": tip}, f.refs(t))
			assert.Equal(t, 1, log.countVerb("push"), "the large closure is pushed by git")
			assert.Contains(t, log.String(), localRemoteFallbackMessage)
			assert.Zero(t, strings.Count(log.String(), looseObjectWrittenMessage), "nothing was written before the hand-over")
			git.CloseLocalRemotes()
		})
	}
}

// TestLocalRemoteWriteSeesARefMovedAfterItsRead: a ref another writer moves
// between this write's read and its transaction fails the transaction's
// expected old value, nothing moves, and the answer is a lost lease.
func TestLocalRemoteWriteSeesARefMovedAfterItsRead(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.first})
	git, _ := newLoggedGitx(f.root)
	local := localRemoteOf(t, git, f.bare)
	local.session.onStep = func(step string, _ *os.Process) {
		if step == refTransactionPrepareStep {
			runGit(t, f.bare, "update-ref", "refs/heads/dispat-b", f.second)
		}
	}

	err := git.PushAtomicAdvances(t.Context(), f.bare, []BranchAdvance{
		{Branch: "dispat-a", OID: f.third, ExpectedOld: f.first},
		{Branch: "dispat-b", OID: f.third, ExpectedOld: f.first},
	})
	require.ErrorIs(t, err, ErrLeaseRejected)
	assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.second}, f.refs(t))
	git.CloseLocalRemotes()
}

// TestLocalRemoteLeaseRefusalRereadsPackedRefs: a lost lease is never
// reported from a kept parse of packed-refs alone. The parse here is made to
// hold old values while the file's state still matches it, as a file
// replaced within one tick of its parse can; the write and the delete read
// the file again and act on the refs where they are.
func TestLocalRemoteLeaseRefusalRereadsPackedRefs(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.second, "refs/heads/dispat-b": f.second})
	runGit(t, f.bare, "pack-refs", "--all", "--prune")
	git, _ := newLoggedGitx(f.root)
	local := localRemoteOf(t, git, f.bare)
	poison := func() {
		_, err := local.refFiles.readPackedRefs()
		require.NoError(t, err)
		local.refFiles.mu.Lock()
		local.refFiles.packed.refs = map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.first}
		local.refFiles.packed.parsedAt = time.Now().Add(time.Hour)
		local.refFiles.mu.Unlock()
	}

	poison()
	require.NoError(t, git.PushAdvance(t.Context(), f.bare, f.third, "dispat-a", f.second))
	poison()
	outcomes, err := git.DeleteRemoteBranchesLease(t.Context(), f.bare, []BranchLease{{Branch: "dispat-b", ExpectedOld: f.second}})
	require.NoError(t, err)
	assert.Equal(t, []BranchOutcome{{Branch: "dispat-b", Result: BranchDeleted}}, outcomes)
	assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.third}, f.refs(t))
	git.CloseLocalRemotes()
}

// TestLocalRemoteWriteFollowsAHookInstalledMidRun: the gate is read at every
// write, so a receive hook installed after the remote was judged local sends
// the next write to the transport, which runs it, with a warning; removing
// it brings the direct path back.
func TestLocalRemoteWriteFollowsAHookInstalledMidRun(t *testing.T) {
	f := newWriteFixture(t)
	git, log := newLoggedGitx(f.root)
	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-a"))
	log.requireNoTransport(t)

	hook := filepath.Join(f.bare, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755))
	err := git.PushCreate(t.Context(), f.bare, f.second, "dispat-b")
	require.ErrorIs(t, err, ErrRemoteRefused)
	assert.Contains(t, err.Error(), "pre-receive hook declined")
	assert.Contains(t, log.String(), `"level":"warn"`)

	require.NoError(t, os.Remove(hook))
	log.Reset()
	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.second, "dispat-b"))
	log.requireNoTransport(t)
	git.CloseLocalRemotes()
}

// TestLocalRemoteWriteGate: each setting and repository shape receive-pack
// would act on sends a write to the transport.
func TestLocalRemoteWriteGate(t *testing.T) {
	cases := map[string]func(t *testing.T, bare string){
		"denyNonFastForwards": func(t *testing.T, bare string) {
			runGit(t, bare, "config", "receive.denyNonFastForwards", "true")
		},
		"fsckObjects": func(t *testing.T, bare string) { runGit(t, bare, "config", "transfer.fsckObjects", "true") },
		"hideRefs":    func(t *testing.T, bare string) { runGit(t, bare, "config", "receive.hideRefs", "refs/heads/x") },
		"hooksPath": func(t *testing.T, bare string) {
			folder := filepath.Join(bare, "elsewhere")
			require.NoError(t, os.MkdirAll(folder, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(folder, "update"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
			runGit(t, bare, "config", "core.hooksPath", "elsewhere")
		},
		"shallow": func(t *testing.T, bare string) {
			require.NoError(t, os.WriteFile(filepath.Join(bare, "shallow"), nil, 0o644))
		},
		"hook configuration": func(t *testing.T, bare string) {
			runGit(t, bare, "config", "hook.audit.command", "true")
			runGit(t, bare, "config", "hook.audit.event", "pre-receive")
		},
		"linked worktrees": func(t *testing.T, bare string) {
			require.NoError(t, os.MkdirAll(filepath.Join(bare, "worktrees", "linked"), 0o755))
		},
		"reference-transaction hook": func(t *testing.T, bare string) {
			writeHook(t, bare, "reference-transaction", "#!/bin/sh\ncat >/dev/null\nexit 0\n")
		},
		"reference-transaction hook in hooksPath": func(t *testing.T, bare string) {
			folder := filepath.Join(bare, "elsewhere")
			require.NoError(t, os.MkdirAll(folder, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(folder, "reference-transaction"),
				[]byte("#!/bin/sh\ncat >/dev/null\nexit 0\n"), 0o755))
			runGit(t, bare, "config", "core.hooksPath", "elsewhere")
		},
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			f := newWriteFixture(t)
			prepare(t, f.bare)
			git, log := newLoggedGitx(f.root)
			require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-a"))
			assert.Equal(t, 1, log.countVerb("push"), "the write went through the transport")
			assert.Contains(t, log.String(), localRemoteFallbackMessage)
			git.CloseLocalRemotes()
		})
	}
	t.Run("git version", func(t *testing.T) {
		f := newWriteFixture(t)
		git, log := newLoggedGitx(f.root)
		defer git.CloseLocalRemotes()
		localRemoteOf(t, git, f.bare).version = "git version 2.29.3"
		require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-a"))
		assert.Equal(t, 1, log.countVerb("push"), "the write went through the transport")
	})
	t.Run("setting stated mid-run", func(t *testing.T) {
		f := newWriteFixture(t)
		git, log := newLoggedGitx(f.root)
		defer git.CloseLocalRemotes()
		require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-a"))
		log.requireNoTransport(t)
		runGit(t, f.bare, "config", "receive.denyNonFastForwards", "true")
		require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-b"))
		assert.Equal(t, 1, log.countVerb("push"), "the write went through the transport")
	})
	t.Run("false settings", func(t *testing.T) {
		f := newWriteFixture(t)
		runGit(t, f.bare, "config", "receive.denyNonFastForwards", "false")
		runGit(t, f.bare, "config", "receive.fsckObjects", "false")
		git, log := newLoggedGitx(f.root)
		require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-a"))
		log.requireNoTransport(t)
		git.CloseLocalRemotes()
	})
}

// TestLocalRemoteWriteRunsTheReferenceTransactionHook: a repository with a
// reference-transaction hook is written by the transport, so the hook sees
// the transaction receive-pack makes, and no verify line of a write in place.
func TestLocalRemoteWriteRunsTheReferenceTransactionHook(t *testing.T) {
	f := newWriteFixture(t)
	record := filepath.Join(t.TempDir(), "transactions")
	hook := fmt.Sprintf("#!/bin/sh\nwhile read line; do echo \"$1 $line\" >> %q; done\n", record)
	require.NoError(t, os.WriteFile(filepath.Join(f.bare, "hooks", "reference-transaction"), []byte(hook), 0o755))
	git, log := newLoggedGitx(f.root)

	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.third, "dispat-a"))
	assert.Equal(t, 1, log.countVerb("push"), "the write went through the transport")
	recorded, err := os.ReadFile(record)
	require.NoError(t, err)
	assert.Contains(t, string(recorded), "committed "+strings.Repeat("0", len(f.third))+" "+f.third+" refs/heads/dispat-a")
	git.CloseLocalRemotes()
}

// TestLocalRemoteSessionEnds: a session whose process dies or is told to stop
// at each step answers what git acknowledged, and leaves no process, lock or
// goroutine behind. A process killed before it prepared answered nothing, so
// the write is unknown, as a push whose helper died is; a transaction git
// itself refused to prepare, here on a lock another writer holds, is refused.
func TestLocalRemoteSessionEnds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	kill := func(process *os.Process) {
		_ = process.Signal(syscall.SIGKILL)
		// The pipe is not read once the process is gone, so wait for it.
		for process.Signal(syscall.Signal(0)) == nil {
			time.Sleep(time.Millisecond)
		}
	}
	cases := []struct {
		name     string
		step     string
		cancel   bool
		locked   bool
		want     string
		wantMove bool
	}{
		{name: "dies before prepare", step: refTransactionPrepareStep, want: "unknown"},
		{name: "refused at prepare", step: refTransactionPrepareStep, locked: true, want: "refused"},
		{name: "dies after prepare", step: refTransactionCommitStep, want: "unknown"},
		{name: "dies after commit", step: refTransactionCommittedStep, want: "applied", wantMove: true},
		{name: "cancelled before commit", step: refTransactionCommitStep, cancel: true, want: "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			git, _ := newLoggedGitx(f.root)
			local := localRemoteOf(t, git, f.bare)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			local.session.onStep = func(step string, process *os.Process) {
				if step != c.step {
					return
				}
				switch {
				case c.cancel:
					cancel()
				case c.locked:
					require.NoError(t, os.WriteFile(filepath.Join(f.bare, "refs", "heads", "dispat-a.lock"), nil, 0o644))
				default:
					kill(process)
				}
			}

			verdict := classifyPushError(git.PushAdvance(ctx, f.bare, f.third, "dispat-a", f.first))
			assert.Equal(t, c.want, verdict)
			want := map[string]string{"refs/heads/dispat-a": f.first}
			if c.wantMove {
				want["refs/heads/dispat-a"] = f.third
			}
			assert.Equal(t, want, f.refs(t))
			if c.cancel {
				assert.NoFileExists(t, filepath.Join(f.bare, "refs", "heads", "dispat-a.lock"),
					"an aborted transaction released its lock")
			}

			// The next write starts a session of its own.
			local.session.onStep = nil
			_ = os.Remove(filepath.Join(f.bare, "refs", "heads", "dispat-a.lock"))
			require.NoError(t, git.PushCreate(t.Context(), f.bare, f.second, "dispat-next"))
			git.CloseLocalRemotes()
			assert.Nil(t, local.session.process)
		})
	}
}

// TestLocalRemoteSessionCancelledAfterCommitWasSent: a caller that stops
// waiting once the commit step was written gets unknown, whatever git then
// does, and the session ends its process.
func TestLocalRemoteSessionCancelledAfterCommitWasSent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	const settleDelay = 50 * time.Millisecond
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
	git, _ := newLoggedGitx(f.root)
	local := localRemoteOf(t, git, f.bare)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	resumed := make(chan struct{})
	local.session.onStep = func(step string, process *os.Process) {
		if step != refTransactionCommitStep {
			return
		}
		// The process cannot answer the commit it is sent until it resumes,
		// which happens only after the caller stopped waiting.
		require.NoError(t, process.Signal(syscall.SIGSTOP))
		go func() {
			defer close(resumed)
			time.Sleep(settleDelay)
			cancel()
			time.Sleep(settleDelay)
			_ = process.Signal(syscall.SIGCONT)
		}()
	}

	err := git.PushAdvance(ctx, f.bare, f.third, "dispat-a", f.first)
	<-resumed
	assert.Equal(t, "unknown", classifyPushError(err))
	assert.Contains(t, []string{f.first, f.third}, f.refs(t)["refs/heads/dispat-a"])
	git.CloseLocalRemotes()
	assert.Nil(t, local.session.process)
}

// TestRefTransactionSessionThatCannotStartIsUnknown: a helper that cannot be
// started answered nothing, so its transaction is unknown, not refused.
func TestRefTransactionSessionThatCannotStartIsUnknown(t *testing.T) {
	f := newWriteFixture(t)
	session := newRefTransactionSession(&LocalGitx{Dir: f.bare}, zerolog.Nop())
	t.Setenv("PATH", t.TempDir())

	result := session.apply(t.Context(), []string{"update refs/heads/dispat-a " + f.first + " " + strings.Repeat("0", len(f.first))})
	assert.Equal(t, refTransactionUnknown, result.outcome)
	require.Error(t, result.reason)
	assert.Nil(t, session.process)
}

// TestLocalRemoteSessionRestartsAfterItsProcessDied: a session whose idle
// process died between transactions is replaced before the next one is told
// anything.
func TestLocalRemoteSessionRestartsAfterItsProcessDied(t *testing.T) {
	f := newWriteFixture(t)
	git, _ := newLoggedGitx(f.root)
	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.first, "dispat-a"))
	local := localRemoteOf(t, git, f.bare)
	local.session.gate <- struct{}{}
	process := local.session.process
	<-local.session.gate
	require.NotNil(t, process)
	require.NoError(t, process.cmd.Process.Kill())
	<-process.exited

	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.second, "dispat-b"))
	assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.first, "refs/heads/dispat-b": f.second}, f.refs(t))
	git.CloseLocalRemotes()
}

// TestLocalRemoteHelpersEndWithTheirOwner: the session and the repository's
// reader end when idle and when the handle closes its local remotes, and no
// goroutine of theirs is left running.
func TestLocalRemoteHelpersEndWithTheirOwner(t *testing.T) {
	f := newWriteFixture(t)
	git, _ := newLoggedGitx(f.root)
	local := localRemoteOf(t, git, f.bare)
	local.session.idleTimeout = 20 * time.Millisecond

	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.third, "dispat-a"))
	local.session.gate <- struct{}{}
	process := local.session.process
	<-local.session.gate
	require.NotNil(t, process)
	select {
	case <-process.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the idle session did not end")
	}

	require.NoError(t, git.PushCreate(t.Context(), f.bare, f.second, "dispat-b"))
	git.CloseLocalRemotes()
	assert.Nil(t, local.session.process)
	assert.Nil(t, local.repository.objectBatch().reader, "the repository's reader ended")
	assert.Eventually(t, func() bool {
		stacks := make([]byte, 1<<20)
		return !strings.Contains(string(stacks[:runtime.Stack(stacks, true)]), "gitx.(*refTransactionProcess)")
	}, 5*time.Second, 10*time.Millisecond, "a session goroutine is left running")
}

// TestLocalRemoteDeleteRunsOwedMaintenance: closing branches in place runs
// the automatic maintenance receive-pack would have run, paced, and logs each
// branch's result by name.
func TestLocalRemoteDeleteRunsOwedMaintenance(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
	git, log := newLoggedGitx(f.root)

	outcomes, err := git.DeleteRemoteBranchesLease(t.Context(), f.bare, []BranchLease{{Branch: "dispat-a", ExpectedOld: f.first}})
	require.NoError(t, err)
	assert.Equal(t, []BranchOutcome{{Branch: "dispat-a", Result: BranchDeleted}}, outcomes)
	assert.Equal(t, 1, log.countVerb("maintenance"))
	assert.Contains(t, log.String(), `"verdict":["deleted"]`, "the delete line names its results")
	git.CloseLocalRemotes()
}

// TestLocalRemoteDeleteInAReftableRepositoryIsGits: a repository keeping its
// refs in a reftable has a stub HEAD file, so which branch HEAD names, which
// receive-pack refuses to delete, is git's to read: deletes go to git push,
// for that branch and every other.
func TestLocalRemoteDeleteInAReftableRepositoryIsGits(t *testing.T) {
	f := newWriteFixture(t)
	reftable := filepath.Join(t.TempDir(), "reftable.git")
	runGit(t, f.root, "init", "-q", "--bare", "--ref-format=reftable", "--initial-branch=dispat-a", reftable)
	runGit(t, f.root, "push", "-q", reftable, f.first+":refs/heads/dispat-a", f.first+":refs/heads/dispat-b")
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()

	for _, branch := range []string{"dispat-a", "dispat-b"} {
		log.Reset()
		_, err := git.DeleteRemoteBranchesLease(t.Context(), reftable, []BranchLease{{Branch: branch, ExpectedOld: f.first}})
		require.NoError(t, err)
		assert.Equal(t, 1, log.countVerb("push"), "the delete of %s went to git push:\n%s", branch, log.String())
	}
}

// TestLocalRemoteWriteNeedsItsTipsInThisCheckout: a tip this checkout lost is
// not found in a copy an earlier attempt left in the repository: git pushes
// only what it holds, so the write goes to git, which fails it.
func TestLocalRemoteWriteNeedsItsTipsInThisCheckout(t *testing.T) {
	f := newWriteFixture(t)
	runGit(t, f.root, "push", "-q", f.bare, f.third+":refs/heads/dispat-left")
	runGit(t, f.bare, "update-ref", "-d", "refs/heads/dispat-left")
	loose := filepath.Join(f.root, ".git", "objects", f.third[:2], f.third[2:])
	require.NoError(t, os.Remove(loose))
	git, log := newLoggedGitx(f.root)

	require.Error(t, git.PushCreate(t.Context(), f.bare, f.third, "dispat-a"))
	assert.Equal(t, 1, log.countVerb("push"), "the write went to git")
	assert.Empty(t, f.refs(t))
	git.CloseLocalRemotes()
}
