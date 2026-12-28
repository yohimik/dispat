// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	continuationTestLibrary   = "lib:build"
	continuationTestApp       = "app:build"
	continuationTestResultOID = "1111111111111111111111111111111111111111"
	continuationTestClaimOID  = "2222222222222222222222222222222222222222"
	continuationTestTermOID   = "3333333333333333333333333333333333333333"
	continuationTestOutputOID = "4444444444444444444444444444444444444444"
	continuationTestAssignOID = "5555555555555555555555555555555555555555"
	continuationTestSettleOID = "8888888888888888888888888888888888888888"
)

// fakeContinuationReturn is a first node that decides continuations.
type fakeContinuationReturn struct {
	*fakeWorkerReturn
	submissions []ChoreographyClaimProposal
	results     []ChoreographyResultProposal
	answers     []func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error)
}

func (f *fakeContinuationReturn) SubmitResultWithContinuation(_ context.Context, p ChoreographyResultProposal,
	_ io.ReadSeeker, c ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
	f.submissions = append(f.submissions, c)
	f.results = append(f.results, p)
	answer := f.answers[min(len(f.submissions), len(f.answers))-1]
	return answer(c)
}

type continuationFixture struct {
	*compiledRefreshFixture
	firstNode *fakeContinuationReturn
}

// newContinuationFixture is a run of lib:build -> app:build plus two
// independent tasks, on a node with two slots, whose first node decides
// continuations.
func newContinuationFixture(t *testing.T) *continuationFixture {
	t.Helper()
	base := newCompiledRefreshFixture(t)
	binding := base.run.binding
	var tasks []ChoreographyTaskSpec
	for _, name := range []string{continuationTestLibrary, continuationTestApp, "api:build", "cli:build"} {
		packageName, _, _ := strings.Cut(name, ":")
		spec := ChoreographyTaskSpec{Task: name, Package: packageName, Kind: KindBuild,
			Branch: FormatChoreographyTaskBranch(binding.Run, name), ReservationOID: strings.Repeat("a", 40),
			Weight: 1, TemplateDigest: strings.Repeat("b", 64), EligibleNodes: []string{base.worker.Node},
			Placement: PlacementWorker, Budget: ChoreographyBudgetBuild}
		if name == continuationTestApp {
			spec.Predecessors = []string{continuationTestLibrary}
		}
		tasks = append(tasks, spec)
	}
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: binding, Node: base.worker.Node, Tasks: tasks})
	require.NoError(t, err)
	var policies []ChoreographyPackagePolicy
	for _, spec := range tasks {
		policies = append(policies, ChoreographyPackagePolicy{Package: spec.Package, Mode: KindRun,
			OnError: packagePolicyContinueOnError})
	}
	outcomes, err := NewChoreographyPackageOutcomeEvaluator(policies)
	require.NoError(t, err)
	require.NoError(t, frontier.AttachOutcomePolicy(outcomes))
	frontier.graphRootOID, frontier.initialized, frontier.started = base.run.rootOID, true, true
	frontier.cursor = base.run.frontier.cursor
	frontier.tasks[continuationTestLibrary].state = frontierBusy
	base.run.frontier = frontier
	firstNode := &fakeContinuationReturn{fakeWorkerReturn: base.client}
	base.run.channel.client = firstNode
	base.worker.compiledRuns = map[string]*workerCompiledRun{binding.Run: base.run}
	return &continuationFixture{compiledRefreshFixture: base, firstNode: firstNode}
}

func (fixture *continuationFixture) finished(task string) *claimedTask {
	return &claimedTask{assignment: Assignment{Header: Header{Run: fixture.run.binding.Run, Task: task, Attempt: 1}},
		claimed: continuationTestResultOID}
}

func (fixture *continuationFixture) offer(t *testing.T, task string) *workerContinuationOffer {
	t.Helper()
	offer, err := fixture.worker.offerContinuation(t.Context(), fixture.finished(task))
	require.NoError(t, err)
	return offer
}

// send submits a Result with the offer as the task goroutine does.
func (fixture *continuationFixture) send(t *testing.T, offer *workerContinuationOffer) error {
	t.Helper()
	_, err := fixture.worker.submitResultWithContinuation(t.Context(), fixture.finished(continuationTestLibrary),
		fixture.run.channel, ChoreographyResultProposal{ChoreographyRunBinding: fixture.run.binding,
			Task: continuationTestLibrary, ProposalID: "result"}, bytes.NewReader(nil), offer)
	return err
}

func (fixture *continuationFixture) resultReceipt() ChoreographyReceipt {
	return ChoreographyReceipt{Kind: choreographyResultKind, OID: continuationTestResultOID, Accepted: true}
}

func (fixture *continuationFixture) answerWith(receipt func(ChoreographyClaimProposal) ChoreographyReceipt) {
	fixture.firstNode.answers = append(fixture.firstNode.answers,
		func(c ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
			return fixture.resultReceipt(), ChoreographyContinuationReply{Receipt: receipt(c), IsAnswered: true}, nil
		})
}

func (fixture *continuationFixture) refuseWith(t *testing.T, reason string) {
	fixture.answerWith(func(c ChoreographyClaimProposal) ChoreographyReceipt {
		return fixture.refusal(t, c, reason)
	})
}

func (fixture *continuationFixture) requireHeld(t *testing.T, count int) {
	t.Helper()
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, count)
	require.Len(t, fixture.worker.slots, count)
}

func TestContinuationNamesTheOneTaskItsSettlementMakesReady(t *testing.T) {
	fixture := newContinuationFixture(t)
	offer := fixture.offer(t, continuationTestLibrary)
	require.NotNil(t, offer)
	require.Equal(t, continuationTestApp, offer.proposal.Task)
	require.True(t, offer.proposal.Continuation)
	require.Empty(t, offer.proposal.InputsDigest, "the claim binds the input identity, not the proposal")
	require.Empty(t, offer.proposal.BindingsDigest)
	require.True(t, offer.proposal.Bindings.isUnbound())
	require.NoError(t, offer.proposal.validate())
	require.Equal(t, fixture.run.frontier.Cursor().OID, offer.proposal.ExpectedLedgerOID)
	fixture.requireHeld(t, 1)
	require.Equal(t, frontierPending, fixture.run.frontier.tasks[continuationTestApp].state)
	require.NotNil(t, fixture.run.pending[continuationTestApp])
}

func TestContinuationTakesTheNodesShareWhenTheSettlementReadiesNoTask(t *testing.T) {
	fixture := newContinuationFixture(t)
	offer := fixture.offer(t, "api:build")
	require.NotNil(t, offer)
	require.Equal(t, "cli:build", offer.proposal.Task, "the finished task is no candidate and lib:build is claimed")
}

// TestContinuationIsAttachedOnlyWhereItsSettlementCanCarryIt: the package
// settlement transaction is the only place a continuation is admitted, and
// a task with no package, or whose package the first node settles itself,
// has none. Only tasks a node can claim count as made ready: where the
// settlement readies a release's next stage, which the first node runs, or
// a task this node may not run, or where this node's feed does not show the
// readied task's other predecessor ended, the node names its share, which
// the first node admits as well.
func TestContinuationIsAttachedOnlyWhereItsSettlementCanCarryIt(t *testing.T) {
	for _, scenario := range []string{"no package", "package settled by the first node",
		"executor-owned child readied", "child not eligible here", "child behind another predecessor",
		"claimable child beside an executor-owned one"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newContinuationFixture(t)
			finished := fixture.run.frontier.tasks[continuationTestLibrary]
			child := fixture.run.frontier.tasks[continuationTestApp]
			isAttached := true
			switch scenario {
			case "no package":
				finished.spec.Package = frontierNoPackage
				isAttached = false
			case "package settled by the first node":
				finished.spec.ExecutorOwned = true
				isAttached = false
			case "executor-owned child readied":
				child.spec.ExecutorOwned = true
			case "child not eligible here":
				child.spec.EligibleNodes = []string{"another-node"}
			case "child behind another predecessor":
				child.remaining++
			case "claimable child beside an executor-owned one":
				stage := fixture.run.frontier.tasks["cli:build"]
				stage.spec.ExecutorOwned, stage.remaining = true, 1
				finished.children = append(finished.children, "cli:build")
			}
			offer := fixture.offer(t, continuationTestLibrary)
			if !isAttached {
				require.Nil(t, offer)
				fixture.requireHeld(t, 0)
				return
			}
			require.NotNil(t, offer)
			fixture.requireHeld(t, 1)
			if scenario == "claimable child beside an executor-owned one" {
				require.Equal(t, continuationTestApp, offer.proposal.Task, "the one claimable task made ready")
				return
			}
			require.NotEqual(t, continuationTestApp, offer.proposal.Task, "the node's share")
		})
	}
}

// TestContinuationShareNeedsItsPreparationByTheSettlement: the node's share
// needs a prepared input and is neither prepared nor made ready by the
// settlement, which would prepare it, as a build held back by a native
// writer of what it reads: the first node would refuse it, so the node
// sends no continuation; once it is prepared, the share is sent.
func TestContinuationShareNeedsItsPreparationByTheSettlement(t *testing.T) {
	fixture := newContinuationFixture(t)
	share := fixture.run.frontier.tasks["cli:build"]
	share.spec.NeedsPreparedInput = true
	require.Nil(t, fixture.offer(t, "api:build"))
	fixture.requireHeld(t, 0)
	share.preparedInputOID = continuationTestOutputOID
	offer := fixture.offer(t, "api:build")
	require.NotNil(t, offer)
	require.Equal(t, "cli:build", offer.proposal.Task)
}

// TestContinuationNamesItsShareWhileTheReadiedTaskHasAProposalPending: the
// task the settlement readies already has an ordinary proposal of this node,
// so the continuation never names it again; it names the node's share,
// which the first node admits as well.
func TestContinuationNamesItsShareWhileTheReadiedTaskHasAProposalPending(t *testing.T) {
	fixture := newContinuationFixture(t)
	fixture.run.pending[continuationTestApp] = &workerCompiledClaim{}
	offer := fixture.offer(t, continuationTestLibrary)
	require.NotNil(t, offer)
	require.NotEqual(t, continuationTestApp, offer.proposal.Task)
	fixture.requireHeld(t, 1)
}

func TestContinuationIsNotAttachedWhileTheNodeDrainsOrStops(t *testing.T) {
	fixture := newContinuationFixture(t)
	fixture.run.frontier.draining = true
	require.Nil(t, fixture.offer(t, continuationTestLibrary))
	fixture.run.frontier.draining = false
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	offer, err := fixture.worker.offerContinuation(stopped, fixture.finished(continuationTestLibrary))
	require.NoError(t, err)
	require.Nil(t, offer)
	fixture.requireHeld(t, 0)
}

func TestContinuationIsNotAttachedWithoutAFreeSlot(t *testing.T) {
	fixture := newContinuationFixture(t)
	fixture.worker.slots <- struct{}{}
	fixture.worker.slots <- struct{}{}
	require.Nil(t, fixture.offer(t, continuationTestLibrary))
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Empty(t, held)
	require.Equal(t, frontierReady, fixture.run.frontier.tasks[continuationTestApp].state)
}

// TestContinuationSkipsATargetWithAVirtualPredecessorOrPinnedInputs: a
// readied task whose input identity the node cannot verify from its feed is
// never named; the node names its share instead. An interpretation run pins
// every input identity and sends no continuation at all.
func TestContinuationSkipsATargetWithAVirtualPredecessorOrPinnedInputs(t *testing.T) {
	fixture := newContinuationFixture(t)
	fixture.run.frontier.tasks[continuationTestLibrary].spec.Virtual = true
	offer := fixture.offer(t, continuationTestLibrary)
	require.NotNil(t, offer)
	require.NotEqual(t, continuationTestApp, offer.proposal.Task)
	fixture.run.frontier.tasks[continuationTestLibrary].spec.Virtual = false
	fixture.run.interpreted = &InterpretedRun{}
	require.Nil(t, fixture.offer(t, "api:build"))
	fixture.requireHeld(t, 1)
}

// A refused continuation gives back its lease intent and slot, is never sent
// again with the same Result, and the node proposes as usual.
func TestRefusedContinuationReleasesItsIntentAndIsNotSentAgain(t *testing.T) {
	fixture := newContinuationFixture(t)
	fixture.parkClaimsOnCapacity(t)
	offer := fixture.offer(t, "api:build")
	require.NotNil(t, offer)
	fixture.refuseWith(t, ChoreographyRefusalBusy)
	require.NoError(t, fixture.send(t, offer))
	require.Len(t, fixture.firstNode.submissions, 1)
	_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	require.Len(t, fixture.firstNode.submissions, 1, "a refused continuation is never sent again")
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Empty(t, held, "the refusal released the intent and the ordinary proposals parked theirs")
	require.Empty(t, fixture.worker.slots)
	require.NotEmpty(t, fixture.proposals, "the node proposed as usual")
	for _, proposal := range fixture.proposals {
		require.False(t, proposal.Continuation)
	}
}

func TestContinuationAFirstNodeDidNotDecideIsReleased(t *testing.T) {
	fixture := newContinuationFixture(t)
	offer := fixture.offer(t, continuationTestLibrary)
	fixture.firstNode.answers = append(fixture.firstNode.answers,
		func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
			return fixture.resultReceipt(), ChoreographyContinuationReply{}, nil
		})
	require.NoError(t, fixture.send(t, offer))
	_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	fixture.requireHeld(t, 0)
	require.Empty(t, fixture.run.pending)
	require.Equal(t, frontierReady, fixture.run.frontier.tasks[continuationTestApp].state)
}

// The line of an attached continuation says why it was attached under the
// field every other choreography line gives a reason in.
func TestContinuationAttachedLineNamesItsReason(t *testing.T) {
	fixture := newContinuationFixture(t)
	var log bytes.Buffer
	fixture.worker.Log = zerolog.New(&log).Level(zerolog.DebugLevel)
	fixture.offer(t, continuationTestLibrary)
	lines := findTestLogLines(log.String(), continuationAttachedMessage)
	require.Len(t, lines, 1, log.String())
	require.Contains(t, lines[0], `"`+ChoreographyReasonLogField+`":"`)
}

// A grant whose claim the node's feed has not applied yet stays unsettled and
// is settled again at the next poll. Its answer is logged once, not at each
// poll: the node's log names one answer for each continuation.
func TestGrantedContinuationWaitingForItsFeedLogsItsAnswerOnce(t *testing.T) {
	fixture := newContinuationFixture(t)
	var log bytes.Buffer
	fixture.worker.Log = zerolog.New(&log).Level(zerolog.DebugLevel)
	offer := fixture.offer(t, continuationTestLibrary)
	fixture.answerWith(func(ChoreographyClaimProposal) ChoreographyReceipt {
		return ChoreographyReceipt{Accepted: true, OID: continuationTestClaimOID,
			AssignmentOID: continuationTestAssignOID, GraphRootOID: fixture.run.rootOID}
	})
	require.NoError(t, fixture.send(t, offer))
	pending := fixture.run.pending[offer.proposal.Task]
	require.NotNil(t, pending)
	for range 3 {
		settlement, err := fixture.worker.settleContinuationClaim(t.Context(), fixture.run, pending)
		require.NoError(t, err)
		require.Equal(t, compiledClaimUnsettled, settlement, "the feed has not applied the claim")
	}
	require.Equal(t, 1, strings.Count(log.String(), continuationAnsweredMessage), log.String())
	require.Contains(t, log.String(), `"`+continuationOutcomeLogField+`":"`+continuationGrantedOutcome+`"`)
}

// An unsettled answer and a lost answer both resubmit the same Result with
// the same continuation, until the first node answers it.
func TestUnsettledContinuationResubmitsTheSameResultAndContinuation(t *testing.T) {
	fixture := newContinuationFixture(t)
	offer := fixture.offer(t, continuationTestLibrary)
	fixture.firstNode.answers = append(fixture.firstNode.answers,
		func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
			return fixture.resultReceipt(), ChoreographyContinuationReply{IsAnswered: true, IsUnsettled: true}, nil
		},
		func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
			return ChoreographyReceipt{}, ChoreographyContinuationReply{}, errors.New("answer lost")
		})
	fixture.refuseWith(t, ChoreographyRefusalNotReady)
	require.NoError(t, fixture.send(t, offer))
	require.Len(t, fixture.firstNode.submissions, 3)
	for index := range fixture.firstNode.submissions {
		require.Equal(t, offer.proposal, fixture.firstNode.submissions[index])
		require.Equal(t, fixture.firstNode.results[0], fixture.firstNode.results[index])
	}
	_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	fixture.requireHeld(t, 0)
}

// A submission that ends without any answer keeps the intent: the
// continuation may have been admitted, and only its receipt settles it.
func TestUnansweredContinuationIsSettledOnlyByItsReceipt(t *testing.T) {
	fixture := newContinuationFixture(t)
	offer := fixture.offer(t, continuationTestLibrary)
	fixture.firstNode.answers = append(fixture.firstNode.answers,
		func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
			return ChoreographyReceipt{}, ChoreographyContinuationReply{}, errors.New("answer lost")
		})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := fixture.worker.submitResultWithContinuation(ctx, fixture.finished(continuationTestLibrary),
		fixture.run.channel, ChoreographyResultProposal{ProposalID: "result"}, bytes.NewReader(nil), offer)
	require.Error(t, err)
	_, err = fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	fixture.requireHeld(t, 1)
	fixture.client.lookup = func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
		return fixture.refusal(t, offer.proposal, ChoreographyRefusalNotReady), true, nil
	}
	_, err = fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
	require.NoError(t, err)
	fixture.requireHeld(t, 0)
}

// The first node judges the share without the node's put-backs, so the two
// can disagree for good. Each finished task then costs one refusal, and the
// node keeps proposing as usual.
func TestPersistentShareMismatchCostsOneRefusalPerFinishedTask(t *testing.T) {
	fixture := newContinuationFixture(t)
	fixture.parkClaimsOnCapacity(t)
	const finishedTasks = 3
	for range finishedTasks {
		offer := fixture.offer(t, "api:build")
		require.NotNil(t, offer)
		fixture.refuseWith(t, ChoreographyRefusalNotReady)
		require.NoError(t, fixture.send(t, offer))
		_, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
		require.NoError(t, err)
		require.NotNil(t, fixture.run.claimRefresh, "the not-ready refusal waits for its fence in the feed")
		fixture.run.claimRefresh = nil
		_, err = fixture.worker.pickCompiledTasks(t.Context(), fixture.run)
		require.NoError(t, err)
		fixture.requireHeld(t, 0)
		// A capacity release requeues the ordinary proposals the fixture
		// parked, so the next finished task finds the same ready tasks.
		for name := range fixture.run.parked {
			require.NoError(t, fixture.run.frontier.RequeueFenced(name))
			delete(fixture.run.parked, name)
		}
	}
	require.Len(t, fixture.firstNode.submissions, finishedTasks, "one refusal per finished task")
	require.NotEmpty(t, fixture.proposals, "the node never stalls on its continuation")
}

func (fixture *continuationFixture) grantedFeed(t *testing.T, pickupID string) {
	t.Helper()
	library := fixture.run.frontier.tasks[continuationTestLibrary]
	library.state = frontierTerminal
	library.terminal = ChoreographyEvent{TaskOID: continuationTestTermOID, OutputOID: continuationTestOutputOID, Succeeded: true}
	app := fixture.run.frontier.tasks[continuationTestApp]
	app.remaining, app.state = frontierNoPredecessors, frontierBusy
	app.preparedInputOID = strings.Repeat("6", 40)
	app.pickups[pickupID] = &choreographyFrontierPickup{claimOID: continuationTestClaimOID, attempt: 1,
		settlementLedgerOID: continuationTestSettleOID}
	app.currentPickupID = pickupID
	fixture.run.frontier.packageSettlements[continuationTestSettleOID] = continuationTestLibrary
}

func (fixture *continuationFixture) derivedAssignment(t *testing.T) Assignment {
	t.Helper()
	digest, err := ChoreographyReadyInputsDigest(fixture.run.binding, continuationTestApp,
		[]ChoreographyInputFinality{{Task: continuationTestLibrary, OID: continuationTestTermOID, Succeeded: true}})
	require.NoError(t, err)
	bindings := ChoreographyTaskBindings{PredecessorResultOIDs: []string{
		choreographyPredecessorIdentity(continuationTestOutputOID, continuationTestTermOID)},
		PreparedInputOID: strings.Repeat("6", 40)}
	bindingsDigest, err := DigestChoreographyTaskBindings(bindings)
	require.NoError(t, err)
	return Assignment{InputsDigest: digest, BindingsDigest: bindingsDigest}
}

// A granted continuation's claim is checked against the identity the node
// derives from the predecessors' terminals and the preparation in the feed,
// never against the proposal's own, which binds none, and only from a claim
// that names a package settlement transaction the feed applied.
func TestGrantedContinuationIsVerifiedAgainstTheIdentityTheNodeDerives(t *testing.T) {
	fixture := newContinuationFixture(t)
	offer := fixture.offer(t, continuationTestLibrary)
	granted := fixture.run.pending[offer.proposal.Task]
	require.NotNil(t, granted)
	require.Error(t, verifyContinuationAssignment(fixture.run, granted, continuationTestClaimOID,
		fixture.derivedAssignment(t)), "the claim is not in the applied feed yet")
	fixture.grantedFeed(t, offer.proposal.PickupID)
	assignment := fixture.derivedAssignment(t)
	require.NoError(t, verifyContinuationAssignment(fixture.run, granted, continuationTestClaimOID, assignment))

	tampered := assignment
	tampered.InputsDigest = strings.Repeat("7", 64)
	require.Error(t, verifyContinuationAssignment(fixture.run, granted, continuationTestClaimOID, tampered))
	tampered = assignment
	tampered.BindingsDigest = strings.Repeat("8", 64)
	require.Error(t, verifyContinuationAssignment(fixture.run, granted, continuationTestClaimOID, tampered))
	require.Error(t, verifyContinuationAssignment(fixture.run, granted, strings.Repeat("9", 40), assignment),
		"a claim the feed shows for another object is not this continuation's")

	pickup := fixture.run.frontier.tasks[continuationTestApp].pickups[offer.proposal.PickupID]
	for _, named := range []string{"", continuationTestResultOID} {
		pickup.settlementLedgerOID = named
		require.Error(t, verifyContinuationAssignment(fixture.run, granted, continuationTestClaimOID, assignment),
			"a claim that names no package settlement transaction does not grant a continuation")
	}
	pickup.settlementLedgerOID = continuationTestSettleOID
	fixture.run.frontier.packageSettlements[continuationTestSettleOID] = continuationTestApp
	require.Error(t, verifyContinuationAssignment(fixture.run, granted, continuationTestClaimOID, assignment),
		"a claim that names the package settlement of another task than the finished one does not grant it")
	fixture.run.frontier.packageSettlements[continuationTestSettleOID] = continuationTestLibrary
	require.NoError(t, verifyContinuationAssignment(fixture.run, granted, continuationTestClaimOID, assignment))
}

// No command starts on a continuation before its pending ref is confirmed:
// a refused pending-ref push leaves the task unstarted and unrecorded.
func TestContinuationStartsOnlyAfterItsPendingRefIsConfirmed(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	seen, err := LoadSeenSet(filepath.Join(t.TempDir(), "seen.json"), time.Now())
	require.NoError(t, err)
	fixture.worker.Seen = seen
	fixture.worker.slots = make(chan struct{}, 1)
	fixture.worker.slots <- struct{}{}
	hook := filepath.Join(fixture.remote.endpoint, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte(workerPickupTestRejectHook), 0o700))
	receipt := ChoreographyReceipt{OID: fixture.task.claimed, AssignmentOID: fixture.task.tip.OID}
	started, _, err := fixture.worker.startContinuation(t.Context(), fixture.task.slotLease, receipt,
		grantedAssignment{assignment: fixture.assignment}, false)
	require.Error(t, err)
	require.False(t, started)
	require.False(t, seen.IsSeen(fixture.assignment.Run, fixture.assignment.Task, fixture.assignment.Attempt),
		"nothing of the task began")
}

// The ledger refusal of a continuation the node already gave back reaches
// the feed after the task is ready again; it must not mark the next ordinary
// selection of that task as refused.
func TestLateContinuationRefusalLeavesTheReturnedTaskSelectable(t *testing.T) {
	fixture := newContinuationFixture(t)
	offer := fixture.offer(t, "api:build")
	require.NotNil(t, offer)
	fixture.run.frontier.ReturnContinuation(offer.proposal.Task)
	event := fixture.fenceEvent()
	event.Task, event.RefusalReason = offer.proposal.Task, ChoreographyRefusalNotReady
	event.TaskOID = fixture.run.frontier.tasks[offer.proposal.Task].tipOID
	require.NoError(t, fixture.run.frontier.ApplyEventPage(fixture.page(event)))
	require.False(t, fixture.run.frontier.tasks[offer.proposal.Task].refusedNotReady)
	require.Equal(t, frontierReady, fixture.run.frontier.tasks[offer.proposal.Task].state)
}

// The task goroutine asks the poll goroutine, which owns the run, for its
// continuation; when the poll goroutine does not take the request in time the
// Result goes alone and nothing is reserved.
func TestContinuationIsRequestedThroughThePollGoroutine(t *testing.T) {
	fixture := newContinuationFixture(t)
	fixture.worker.makeWakeChannels()
	task := fixture.finished(continuationTestLibrary)
	task.assignment.GraphRootOID = fixture.run.rootOID
	require.Nil(t, fixture.worker.requestContinuation(t.Context(), task, StatusSucceeded, fixture.run.channel),
		"no poll goroutine took the request")
	fixture.requireHeld(t, 0)
	served := make(chan struct{})
	go func() {
		defer close(served)
		fixture.worker.serveContinuationRequest(t.Context(), <-fixture.worker.continuationRequests)
	}()
	require.Nil(t, fixture.worker.requestContinuation(t.Context(), task, StatusFailed, fixture.run.channel),
		"a failed task carries no continuation")
	offer := fixture.worker.requestContinuation(t.Context(), task, StatusSucceeded, fixture.run.channel)
	<-served
	require.NotNil(t, offer)
	require.Equal(t, continuationTestApp, offer.proposal.Task)
	fixture.requireHeld(t, 1)
}

// A continuation's signed document leaves its inputs digest to the claim,
// so every check that compares a claim document with a bound digest accepts
// the unbound form for a continuation only, and only against a bound digest.
func TestClaimDocumentInputsDigestIsBoundOnlyByItsOwnForm(t *testing.T) {
	ordinary := ChoreographyClaimProposal{InputsDigest: "digest"}
	require.True(t, ordinary.isInputsDigestBound("digest"))
	require.False(t, ordinary.isInputsDigestBound("other"))
	require.False(t, ChoreographyClaimProposal{}.isInputsDigestBound("digest"), "an unbound ordinary proposal binds nothing")
	continuation := ChoreographyClaimProposal{Continuation: true}
	require.True(t, continuation.isInputsDigestBound("digest"))
	require.False(t, continuation.isInputsDigestBound(""))
	continuation.InputsDigest = "digest"
	require.False(t, continuation.isInputsDigestBound("digest"), "a continuation document never binds a digest itself")
}
