// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// The first node makes the loose object folders of its own store and of the
// canonical mailbox beside the run, and Close waits for that to end before it
// touches the mailbox.
func TestTheFirstNodeMakesItsObjectFoldersAheadAndCloseWaitsForIt(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	c := &Coordinator{Log: zerolog.Nop()}
	c.makeObjectFoldersAhead(t.Context(), fixture.mailbox, objectFoldersByFirstClaim)
	require.NotNil(t, c.stopObjectFolders)
	c.objectFolders.Wait()
	for _, store := range []string{fixture.store, fixture.endpoint} {
		for _, folder := range []string{"00", "7f", "ff"} {
			require.DirExists(t, filepath.Join(store, "objects", folder))
		}
	}
	c.stopObjectFoldersAhead()
	require.Nil(t, c.stopObjectFolders)
	c.stopObjectFoldersAhead()
	entries, err := os.ReadDir(filepath.Join(fixture.store, "objects"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(entries), 256)
}

// A node makes the loose object folders of its cache and of its mailbox's
// stores while it serves, and has stopped doing so once Serve returns.
func TestANodeMakesItsObjectFoldersAheadWhileItServes(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	cache := t.TempDir()
	runGitIn(t, cache, "init", "-q", "--bare")
	cacheGit := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	cacheGit.RememberImmutableObjects()
	t.Cleanup(cacheGit.CloseObjectReader)
	w := &Worker{Mailbox: fixture.mailbox, Cache: cacheGit, Log: zerolog.Nop()}
	<-w.makeNodeObjectFoldersAhead(t.Context(), objectFoldersByFirstCommand)
	for _, store := range []string{fixture.store, fixture.endpoint, cache} {
		require.DirExists(t, filepath.Join(store, "objects", "a5"))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	<-w.makeNodeObjectFoldersAhead(ctx, objectFoldersByFirstCommand)
}

// A fresh node's cache is no repository before its first poll prepares it,
// and the poll that prepares it makes no folder: the run's start, up to its
// first build, keeps the processor. The node's first task command starts the
// making: the command blocks until the test has seen the making end, once; a
// later command starts nothing more, and a store prepared again after a
// failure starts nothing.
func TestANodeMakesItsObjectFoldersWhenItsFirstCommandStarts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the command blocks on a POSIX named pipe")
	}
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	cache := filepath.Join(t.TempDir(), "cache")
	require.NoError(t, os.MkdirAll(cache, 0o755))
	cacheGit := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	t.Cleanup(cacheGit.CloseObjectReader)
	t.Cleanup(cacheGit.CloseLocalRemotes)
	signer, err := NewSigner("folders")
	require.NoError(t, err)
	logged := &lockedBuffer{}
	prepared := 0
	// As a node runs: its mailbox's store is its cache.
	w := &Worker{Node: "folders", Mailbox: NewGitMailbox(fixture.endpoint, cacheGit, signer, zerolog.Nop()), Cache: cacheGit,
		Log: zerolog.New(logged).Level(zerolog.DebugLevel),
		PrepareStore: func(ctx context.Context) error {
			prepared++
			return cacheGit.InitBareStore(ctx)
		}}
	w.setObjectFoldersCtx(t.Context())
	require.NoError(t, w.prepareStores(t.Context()))
	require.Nil(t, w.objectFolders, "the poll that prepares the stores makes no folder")
	require.NoDirExists(t, filepath.Join(cache, "objects", "a5"))
	require.NotContains(t, logged.String(), objectFoldersMadeMessage)

	frame, release := blockedCommandFrame(t)
	outcome := make(chan taskOutcome, 1)
	go func() { outcome <- w.runFrame(t.Context(), frame) }()
	var started <-chan struct{}
	require.Eventually(t, func() bool {
		w.objectFoldersMu.Lock()
		defer w.objectFoldersMu.Unlock()
		started = w.objectFolders
		return started != nil
	}, time.Minute, time.Millisecond, "the first command started the making")
	<-started
	release()
	require.Equal(t, StatusSucceeded, (<-outcome).status)
	for _, store := range []string{fixture.endpoint, cache} {
		require.DirExists(t, filepath.Join(store, "objects", "a5"))
	}
	require.Contains(t, logged.String(), objectFoldersMadeMessage)
	require.Contains(t, logged.String(), `"`+objectFoldersStartedByLogField+`":"`+objectFoldersByFirstCommand+`"`)
	require.Equal(t, StatusSucceeded, w.runFrame(t.Context(), folderCommandFrame(t, "true")).status)
	require.Equal(t, started, w.objectFolders, "a later command starts nothing more")
	require.NoError(t, w.prepareStores(t.Context()))
	require.Equal(t, started, w.objectFolders, "a store prepared again after a failure starts nothing more")
	require.Equal(t, 2, prepared)
}

// Serve gives its first task command the context the folders are made
// under: a command run while Serve polls makes them, and the making has
// ended once Serve returns.
func TestAFirstCommandWhileServePollsMakesTheFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs a POSIX shell command")
	}
	fixture := newCacheFixture(t)
	worker := fixture.worker
	logged := &lockedBuffer{}
	worker.Log = zerolog.New(logged).Level(zerolog.DebugLevel)
	worker.IdleTimeout = time.Second
	prepare := worker.PrepareStore
	ran := 0
	worker.PrepareStore = func(ctx context.Context) error {
		if err := prepare(ctx); err != nil {
			return err
		}
		ran++
		// Stands in for the first task the poll claims.
		require.Equal(t, StatusSucceeded, worker.runFrame(ctx, folderCommandFrame(t, "true")).status)
		return nil
	}
	require.Equal(t, StopIdle, worker.Serve(t.Context()))
	require.Equal(t, 1, ran)
	require.Equal(t, 256, countObjectFolders(t, fixture.node.store))
	require.Contains(t, logged.String(), `"`+objectFoldersStartedByLogField+`":"`+objectFoldersByFirstCommand+`"`)
	require.Nil(t, worker.objectFolders, "Serve forgets the making it waited for")
}

// A command that starts once Serve has stopped making folders, or before it
// makes any, starts no making: each folder is then made by its first object.
func TestACommandOutsideServeMakesNoFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs a POSIX shell command")
	}
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	w := &Worker{Node: "folders", Mailbox: fixture.mailbox, Log: zerolog.Nop()}
	require.Equal(t, StatusSucceeded, w.runFrame(t.Context(), folderCommandFrame(t, "true")).status)
	require.Nil(t, w.objectFolders)
	ctx, cancel := context.WithCancel(t.Context())
	w.setObjectFoldersCtx(ctx)
	cancel()
	require.Equal(t, StatusSucceeded, w.runFrame(t.Context(), folderCommandFrame(t, "true")).status)
	require.Nil(t, w.objectFolders)
}

// folderCommandFrame is a host task frame running one command in a folder of
// its own.
func folderCommandFrame(t *testing.T, command string) taskFrameOptions {
	t.Helper()
	return folderCommandFrameIn(t.TempDir(), command)
}

func folderCommandFrameIn(dir, command string) taskFrameOptions {
	assignment := Assignment{Header: Header{Kind: KindRun}, Package: &AssignmentPackage{Name: "core"}, Script: "Test",
		Frame: &AssignmentFrame{Commands: []string{command}}}
	return taskFrameOptions{Task: &claimedTask{}, Assignment: assignment, CheckoutRoot: dir, Dir: dir, Log: zerolog.Nop()}
}

// blockedCommandFrame is a host task frame whose command reads a named pipe
// in its folder, so it runs until release writes to it. release is also
// called when the test ends, so a failed test leaves no command behind.
func blockedCommandFrame(t *testing.T) (taskFrameOptions, func()) {
	t.Helper()
	dir := t.TempDir()
	gate := filepath.Join(dir, "gate")
	out, err := exec.Command("mkfifo", gate).CombinedOutput()
	require.NoError(t, err, string(out))
	var once sync.Once
	release := func() {
		once.Do(func() {
			// Opened for reading too, the pipe never blocks the opening.
			pipe, err := os.OpenFile(gate, os.O_RDWR, 0)
			if err != nil {
				return
			}
			_, _ = pipe.WriteString("go\n")
			_ = pipe.Close()
		})
	}
	t.Cleanup(release)
	return folderCommandFrameIn(dir, "read line < gate"), release
}

// The first node makes no folder when its broker is attached, nor for a claim
// it refuses. The first claim it accepts starts the making, which Close
// stops and waits for; a later claim, or one accepted after Close, starts
// nothing more.
func TestTheFirstNodeMakesItsObjectFoldersAtItsFirstAcceptedClaim(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	b, proposal := newFolderClaimBroker(t)
	logged := &lockedBuffer{}
	c := &Coordinator{Log: zerolog.New(logged).Level(zerolog.TraceLevel), Run: b.binding.Run,
		canonicalMailbox: fixture.mailbox, choreographyInitialized: true, GraphRootOID: "complete-root"}
	persist := &GitChoreographyPersist{opts: GitChoreographyOptions{Binding: b.binding, Mailbox: fixture.mailbox}}
	require.NoError(t, c.AttachChoreography(t.Context(), persist, b))
	require.Nil(t, c.stopObjectFolders, "attaching the broker makes no folder")
	stale := proposal
	stale.ProposalID, stale.ExpectedLedgerOID = "stale", "older-ledger"
	refused, err := b.AcceptClaim(t.Context(), stale)
	require.NoError(t, err)
	require.True(t, refused.Refused)
	require.Nil(t, c.stopObjectFolders, "a refused claim makes no folder")
	accepted, err := b.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	c.objectFoldersMu.Lock()
	isStarted := c.stopObjectFolders != nil
	c.objectFoldersMu.Unlock()
	require.True(t, isStarted, "the first accepted claim starts the making")
	c.objectFolders.Wait()
	for _, store := range []string{fixture.store, fixture.endpoint} {
		for _, folder := range []string{"00", "7f", "ff"} {
			require.DirExists(t, filepath.Join(store, "objects", folder))
		}
	}
	startedBy := `"` + objectFoldersStartedByLogField + `":"` + objectFoldersByFirstClaim + `"`
	require.Equal(t, 1, strings.Count(logged.String(), startedBy))
	c.makeObjectFoldersAtFirstClaim()
	c.objectFolders.Wait()
	require.Equal(t, 1, strings.Count(logged.String(), startedBy), "a later claim starts nothing more")
	c.stopObjectFoldersAhead()
	require.Nil(t, c.stopObjectFolders)
	c.makeObjectFoldersAtFirstClaim()
	require.Nil(t, c.stopObjectFolders, "a claim accepted after Close starts nothing")
	c.makeObjectFoldersAhead(t.Context(), fixture.mailbox, objectFoldersByFirstClaim)
	require.Nil(t, c.stopObjectFolders, "nor does any making asked for after Close")
	c.objectFolders.Wait()
	require.Equal(t, 1, strings.Count(logged.String(), startedBy))
}

// String is everything logged so far.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// newFolderClaimBroker is a broker with one ready build task and the claim a
// peer proposes for it, which the broker accepts.
func newFolderClaimBroker(t *testing.T) (*FirstNodeBroker, ChoreographyClaimProposal) {
	t.Helper()
	binding := ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
	inputsDigest, err := ChoreographyReadyInputsDigest(binding, "build", nil)
	require.NoError(t, err)
	spec := ChoreographyTaskSpec{Task: "build", Kind: string(KindBuild), Branch: FormatChoreographyTaskBranch(binding.Run, "build"),
		ReservationOID: "reservation", InputsDigest: inputsDigest, Budget: ChoreographyBudgetBuild, Weight: 1, Placement: PlacementWorker}
	persist := &acceptedCallbackPersist{binding: binding, root: "complete-root", head: "ledger-head"}
	b, err := NewFirstNodeBroker(FirstNodeBrokerOptions{Binding: binding, GraphRootOID: persist.root,
		InitialMembershipEpochOID: "initial-epoch", FirstNode: "first", Tasks: []ChoreographyTaskSpec{spec},
		Members: []ChoreographyRuntimeNode{{Name: "first", First: true, Capacity: 1, Platform: "linux/amd64", AuthorityID: "0123456789abcdef0123456789abcdef"},
			{Name: "peer", Capacity: 1, Platform: "linux/amd64", AuthorityID: "11111111111111111111111111111111"}},
		NodeCapacity: map[string]int{"first": 1, "peer": 1}, Budgets: map[string]int{ChoreographyBudgetBuild: 1}, Persist: persist})
	require.NoError(t, err)
	b.executionStarted = true
	return b, ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task, Attempt: 1,
		Node: "peer", Branch: spec.Branch, ExpectedOID: spec.ReservationOID, ExpectedLedgerOID: persist.head,
		GraphRootOID: persist.root, MembershipEpochOID: "initial-epoch", CapacityAuthorityID: "11111111111111111111111111111111",
		LeaseIntentID: nodeSlotLeaseID(NodeSlotIntent{Run: binding.Run, Task: spec.Task, Attempt: 1}), LeaseWeight: 1,
		InputsDigest: inputsDigest, ProposalID: "accepted"}
}

// A node whose folders were all there already says so at trace level only,
// and never that it made any.
func TestANodeWithEveryFolderSaysNothingWasMade(t *testing.T) {
	fixture := newMailboxFixture(t)
	t.Cleanup(fixture.git.CloseObjectReader)
	t.Cleanup(fixture.git.CloseLocalRemotes)
	w := &Worker{Mailbox: fixture.mailbox, Log: zerolog.Nop()}
	<-w.makeNodeObjectFoldersAhead(t.Context(), objectFoldersByFirstCommand)
	var logged bytes.Buffer
	w.Log = zerolog.New(&logged).Level(zerolog.TraceLevel)
	<-w.makeNodeObjectFoldersAhead(t.Context(), objectFoldersByFirstCommand)
	require.NotContains(t, logged.String(), objectFoldersMadeMessage)
	require.Contains(t, logged.String(), objectFoldersNoneMessage)
}
