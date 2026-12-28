//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// continuationCheckoutFixture is the continuation fixture on a node whose
// cache holds the finished task's source snapshot, and whose run knows the
// template of the task the finished one makes ready.
type continuationCheckoutFixture struct {
	*continuationFixture
	finishedTask *claimedTask
}

func newContinuationCheckoutFixture(t *testing.T) continuationCheckoutFixture {
	t.Helper()
	fixture := newContinuationFixture(t)
	cache := t.TempDir()
	runGitIn(t, cache, "init", "-q", "--bare")
	git := &gitx.LocalGitx{Dir: cache, Log: zerolog.Nop()}
	t.Cleanup(git.CloseObjectReader)
	t.Cleanup(git.CloseLocalRemotes)
	fixture.worker.Cache = git
	snapshot := continuationCheckoutSnapshot(t, git, "source\n")
	fixture.run.templates = map[string]ChoreographyCompiledTemplate{continuationTestApp: {
		Task: continuationTestApp, Kind: KindBuild, Weight: 1,
		Package: &AssignmentPackage{Name: "app", Repository: "root"},
		Frame:   &AssignmentFrame{Commands: []string{"true"}}}}
	finished := fixture.finished(continuationTestLibrary)
	finished.assignment.Repositories = []AssignmentRepository{{Name: "root", Path: ".", Snapshot: snapshot}}
	return continuationCheckoutFixture{continuationFixture: fixture, finishedTask: finished}
}

// continuationCheckoutSnapshot commits one file of the given content to git.
func continuationCheckoutSnapshot(t *testing.T, git *gitx.LocalGitx, content string) string {
	t.Helper()
	plumbing := gitx.NewPlumbing(git)
	blob := plumbing.HashObject(t.Context(), strings.NewReader(content))
	tree := plumbing.MakeTree(t.Context(), []gitx.TreeEntry{{Mode: gitx.TreeModeFile, Type: "blob", OID: blob, Name: "main.txt"}})
	snapshot := plumbing.CommitTree(t.Context(), tree, nil, KindSnapshot)
	require.NoError(t, plumbing.Err())
	return snapshot
}

// reserve offers the continuation and waits for its checkout to be made.
func (fixture continuationCheckoutFixture) reserve(t *testing.T) (*workerContinuationOffer, *checkoutAhead) {
	t.Helper()
	offer, err := fixture.worker.offerContinuation(t.Context(), fixture.finishedTask)
	require.NoError(t, err)
	require.NotNil(t, offer)
	pending := fixture.run.pending[offer.proposal.Task]
	require.NotNil(t, pending)
	ahead := pending.checkout
	require.NotNil(t, ahead, "the reservation started the continuation's checkout")
	_, isMade, err := ahead.wait(ahead.dir)
	require.NoError(t, err)
	require.True(t, isMade)
	require.Equal(t, filepath.Join(fixture.worker.StateDir, taskWorkDir,
		formatTaskFolder(fixture.run.binding.Run, continuationTestApp, offer.proposal.Attempt)), ahead.dir)
	return offer, ahead
}

// A continuation that is refused, not decided or never sent gives its slot
// back and removes the checkout its reservation made, off the poll path: the
// folder and its worktree record are gone once the node's goroutines end.
func TestAContinuationThatDoesNotStartRemovesTheCheckoutItsReservationMade(t *testing.T) {
	for _, answer := range []string{continuationRefusedOutcome, continuationNotDecidedOutcome, continuationNotSentOutcome} {
		t.Run(answer, func(t *testing.T) {
			fixture := newContinuationCheckoutFixture(t)
			worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
			offer, ahead := fixture.reserve(t)
			require.Equal(t, worktrees+1, checkoutAheadTestWorktrees(t, fixture.worker.Cache))
			switch answer {
			case continuationRefusedOutcome:
				fixture.refuseWith(t, ChoreographyRefusalNotReady)
				require.NoError(t, fixture.send(t, offer))
			case continuationNotDecidedOutcome:
				fixture.firstNode.answers = append(fixture.firstNode.answers,
					func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
						return fixture.resultReceipt(), ChoreographyContinuationReply{}, nil
					})
				require.NoError(t, fixture.send(t, offer))
			case continuationNotSentOutcome:
				offer.outcome <- workerContinuationOutcome{isUnsent: true, evidenceOID: offer.proposal.ExpectedLedgerOID}
			}
			_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
			require.NoError(t, err)
			require.NotContains(t, fixture.run.pending, continuationTestApp)
			fixture.worker.running.Wait()
			require.NoDirExists(t, ahead.dir, "the task folder is removed")
			require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "no worktree is left")
			held, err := fixture.worker.NodeSlots.Held(t.Context())
			require.NoError(t, err)
			for _, lease := range held {
				require.NotEqual(t, continuationTestApp, lease.Intent.Task, "the continuation's slot is free")
			}
		})
	}
}

// A node that stops while its continuation is undecided removes the checkout
// its reservation made before Serve returns: the attempt has no accepted claim
// and may be claimed again after a restart. The continuation's intent is held,
// so the start-up cleanup keeps the task folders: only the stop removes it.
func TestANodeThatStopsRemovesTheCheckoutOfItsUndecidedContinuation(t *testing.T) {
	fixture := newContinuationCheckoutFixture(t)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	_, ahead := fixture.reserve(t)
	require.DirExists(t, ahead.dir)
	stopped, stop := context.WithCancel(t.Context())
	stop()
	done := make(chan string, 1)
	go func() { done <- fixture.worker.Serve(stopped) }()
	select {
	case <-done:
	case <-time.After(time.Minute):
		t.Fatal("Serve did not return")
	}
	require.NoDirExists(t, ahead.dir)
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "no worktree is left")
	require.Nil(t, fixture.run.pending[continuationTestApp].checkout)
}

// A node killed while its continuation is undecided leaves the checkout its
// reservation made, and its restart keeps it, as it keeps every task folder
// while a lease of its slot journal is held: here the continuation's own.
func TestTheCheckoutOfAContinuationLeftByAKilledNodeStaysWhileItsIntentIsHeld(t *testing.T) {
	fixture := newContinuationCheckoutFixture(t)
	_, ahead := fixture.reserve(t)
	require.DirExists(t, ahead.dir)
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.NotEmpty(t, held, "the continuation's intent is in the journal")
	restarted, mailbox := newWorkerFixture(t, "", ChainTip{}, nil)
	mailbox.heads = nil
	restarted.StateDir = fixture.worker.StateDir
	restarted.NodeSlots = fixture.worker.NodeSlots
	restarted.IdleTimeout = workerRestartTaskDirIdle
	ctx, cancel := context.WithTimeout(context.Background(), workerRestartTaskDirBound)
	defer cancel()
	restarted.Serve(ctx)
	require.DirExists(t, ahead.dir, "a held lease keeps the start from clearing task folders")
}

// An attempt claimed again whose folder an earlier process left, as a killed
// node leaves a continuation's checkout, still runs: the checkout made ahead
// fails on that folder, and the start removes it, forgets its worktree record
// and makes the checkout again.
func TestAnAttemptWhoseFolderAnEarlierProcessLeftIsMadeAgain(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	assignment.Frame = &AssignmentFrame{Commands: []string{"test -f main.txt"}}
	left := fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())
	_, isMade, err := left.wait(left.dir)
	require.NoError(t, err)
	require.True(t, isMade)
	// The next process remembers nothing of it, and has pruned its records
	// before the folder was there to be seen as missing.
	fixture.worker.worktreePrune.mu.Lock()
	fixture.worker.worktreePrune.isCurrent = true
	fixture.worker.worktreePrune.mu.Unlock()
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())
	_, isMade, err = ahead.wait(ahead.dir)
	require.True(t, isMade)
	require.Error(t, err, "the folder is already there")
	task := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed,
		stop: func() {}, ahead: ahead}
	outcome := fixture.worker.runTask(t.Context(), task, zerolog.Nop())
	defer outcome.releaseCheckout()
	require.Equal(t, StatusSucceeded, outcome.status, "%+v", outcome)
}

// continuationStartMarker is a file the checkout made ahead holds and a
// checkout made at the start does not.
const continuationStartMarker = "made-at-reservation"

// startContinuationIn starts the pickup fixture's claim as a granted
// continuation with ahead as the checkout its reservation made, and answers
// the log of the start and whether its command found the marker.
func startContinuationIn(t *testing.T, fixture workerPickupFixture, assignment Assignment,
	ahead *checkoutAhead) (string, string) {
	t.Helper()
	_, isMade, err := ahead.wait(ahead.dir)
	require.NoError(t, err)
	require.True(t, isMade)
	require.NoError(t, os.WriteFile(filepath.Join(ahead.checkout.root, continuationStartMarker), nil, 0o600))
	found := filepath.Join(t.TempDir(), "found")
	assignment.Frame = &AssignmentFrame{Commands: []string{
		"test -f main.txt && { test -f " + continuationStartMarker + " && echo early || echo remade; } >" + found}}
	worker := fixture.worker
	worker.Seen = newSeenSetForTest(t)
	worker.slots = make(chan struct{}, 1)
	worker.slots <- struct{}{}
	var logged strings.Builder
	worker.Log = zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.TraceLevel)
	started, _, err := worker.startContinuation(t.Context(), fixture.task.slotLease,
		ChoreographyReceipt{OID: fixture.task.claimed, AssignmentOID: fixture.task.tip.OID},
		grantedAssignment{assignment: assignment, ahead: ahead,
			head: gitx.RemoteHead{Name: fixture.task.tip.Branch, OID: fixture.task.claimed}}, false)
	require.NoError(t, err)
	require.True(t, started)
	worker.running.Wait()
	ran, err := os.ReadFile(found)
	require.NoError(t, err, "the command ran: %s", logged.String())
	return logged.String(), strings.TrimSpace(string(ran))
}

// A granted continuation whose claim binds exactly the snapshots its
// reservation checked out starts its command in that checkout: its start
// adds no worktree of its own.
func TestAGrantedContinuationStartsInTheCheckoutItsReservationMade(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())
	logged, ran := startContinuationIn(t, fixture, assignment, ahead)
	require.Equal(t, "early", ran, "the command ran in the checkout made at the reservation")
	require.NotContains(t, logged, checkoutAheadStartedMessage, "the start made no checkout of its own")
	require.NotContains(t, logged, checkoutAheadRemadeMessage)
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "the checkout is removed after the task")
}

// A granted continuation whose claim binds other snapshots than the ones its
// reservation checked out, here another commit of the same repository, is
// not run in that checkout: the start says why at debug, removes it, and
// runs the command in a checkout of what the claim binds.
func TestAGrantedContinuationWhoseClaimBindsOtherSnapshotsIsCheckedOutAgain(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	worktrees := checkoutAheadTestWorktrees(t, fixture.worker.Cache)
	guess := assignment
	guess.Repositories = []AssignmentRepository{{Name: "root", Path: ".",
		Snapshot: continuationCheckoutSnapshot(t, fixture.worker.Cache, "another source\n")}}
	ahead := fixture.worker.materializeAhead(t.Context(), guess, zerolog.Nop())
	logged, ran := startContinuationIn(t, fixture, assignment, ahead)
	require.Equal(t, "remade", ran, "the command ran in a checkout of what the claim binds")
	require.Contains(t, logged, checkoutAheadRemadeMessage)
	require.Contains(t, logged, assignment.Repositories[0].Snapshot, "the reason names what the claim binds")
	require.Contains(t, logged, checkoutAheadStartedMessage, "the start made the checkout again")
	require.Equal(t, worktrees, checkoutAheadTestWorktrees(t, fixture.worker.Cache), "no worktree is left")
}

// A checkout made ahead that failed is made again by the task's start rather
// than failing the task: a continuation's is made under the node's context,
// not the task's. The git here fails the first worktree add it is asked for.
func TestACheckoutMadeAheadThatFailedIsMadeAgainAtTheStart(t *testing.T) {
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	directory := t.TempDir()
	failed := filepath.Join(directory, "failed-once")
	script := fmt.Sprintf(`#!/bin/sh
case " $* " in
*" worktree add "*)
	if [ ! -e %q ]; then : >%q; echo "the first add fails" >&2; exit 1; fi ;;
esac
exec %q "$@"
`, failed, failed, realGit)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "git"), []byte(script), 0o755))
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	fixture := newWorkerPickupFixture(t)
	assignment := runnableCheckoutAheadAssignment(t, fixture)
	assignment.Frame = &AssignmentFrame{Commands: []string{"test -f main.txt"}}
	ahead := fixture.worker.materializeAhead(t.Context(), assignment, zerolog.Nop())
	_, isMade, err := ahead.wait(ahead.dir)
	require.True(t, isMade)
	require.Error(t, err, "the checkout ahead failed")
	var logged strings.Builder
	task := &claimedTask{assignment: assignment, tip: fixture.task.tip, claimed: fixture.task.claimed,
		stop: func() {}, ahead: ahead}
	outcome := fixture.worker.runTask(t.Context(), task, zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.DebugLevel))
	require.Equal(t, StatusSucceeded, outcome.status, "%+v", outcome)
	require.Contains(t, logged.String(), checkoutAheadFailedMessage)
	outcome.releaseCheckout()
}
