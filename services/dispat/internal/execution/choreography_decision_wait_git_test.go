// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	decisionWaitGitNetwork      = "tcp"
	decisionWaitGitLoopback     = "127.0.0.1:0"
	decisionWaitGitURLFormat    = "git://%s/stalled.git"
	decisionWaitGitMissing      = "missing.git"
	decisionWaitGitWaitLimit    = 30 * time.Second
	decisionWaitGitShortRequest = 500 * time.Millisecond
	decisionWaitGitNodeA        = "node-a"
)

// decisionWaitStalledRemote is a git daemon that accepts every connection
// and never answers: a git process talking to it runs until it is killed.
type decisionWaitStalledRemote struct {
	url      string
	accepted chan struct{}
	mu       sync.Mutex
	conns    []net.Conn
}

func newDecisionWaitStalledRemote(t *testing.T) *decisionWaitStalledRemote {
	t.Helper()
	listener, err := net.Listen(decisionWaitGitNetwork, decisionWaitGitLoopback)
	require.NoError(t, err)
	remote := &decisionWaitStalledRemote{url: fmt.Sprintf(decisionWaitGitURLFormat, listener.Addr()),
		accepted: make(chan struct{}, 1)}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			remote.mu.Lock()
			remote.conns = append(remote.conns, conn)
			remote.mu.Unlock()
			select {
			case remote.accepted <- struct{}{}:
			default:
			}
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		remote.mu.Lock()
		defer remote.mu.Unlock()
		for _, conn := range remote.conns {
			_ = conn.Close()
		}
	})
	return remote
}

// decisionWaitTransport sends the mailbox's listings and fetches, or its
// pushes, to another remote while one is set: one that does not exist, or
// one that never answers. Every failure is a real git process's.
type decisionWaitTransport struct {
	transportx
	mu      sync.Mutex
	reads   string
	pushes  string
	isReads bool
}

func (t *decisionWaitTransport) readRemote(remote string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.reads != "" {
		return t.reads
	}
	return remote
}

func (t *decisionWaitTransport) pushRemote(remote string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pushes != "" {
		return t.pushes
	}
	return remote
}

func (t *decisionWaitTransport) set(reads, pushes string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reads, t.pushes = reads, pushes
}

func (t *decisionWaitTransport) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	return t.transportx.ListRemoteHeads(ctx, t.readRemote(remote), pattern)
}

func (t *decisionWaitTransport) ListRemoteHeadsExact(ctx context.Context, remote string, branches []string) ([]gitx.RemoteHead, error) {
	return t.transportx.ListRemoteHeadsExact(ctx, t.readRemote(remote), branches)
}

func (t *decisionWaitTransport) FetchRefs(ctx context.Context, remote string, branches []string) error {
	return t.transportx.FetchRefs(ctx, t.readRemote(remote), branches)
}

func (t *decisionWaitTransport) PushCreate(ctx context.Context, remote, oid, branch string) error {
	return t.transportx.PushCreate(ctx, t.pushRemote(remote), oid, branch)
}

func (t *decisionWaitTransport) PushCreateAtomic(ctx context.Context, remote string, refs []gitx.CreateRef) error {
	return t.transportx.PushCreateAtomic(ctx, t.pushRemote(remote), refs)
}

func (t *decisionWaitTransport) PushAdvance(ctx context.Context, remote, oid, branch, expectedOld string) error {
	return t.transportx.PushAdvance(ctx, t.pushRemote(remote), oid, branch, expectedOld)
}

func (t *decisionWaitTransport) PushAtomicAdvances(ctx context.Context, remote string, refs []gitx.BranchAdvance) error {
	return t.transportx.PushAtomicAdvances(ctx, t.pushRemote(remote), refs)
}

// decisionWaitGitFixture is a first node over a real coordination
// repository, its bound kept on a mock clock, and a claim of its task.
type decisionWaitGitFixture struct {
	mailbox   *mailboxFixture
	persist   *GitChoreographyPersist
	broker    *FirstNodeBroker
	transport *decisionWaitTransport
	clock     *clock.Mock
	claim     ChoreographyClaimProposal
}

func newDecisionWaitGitFixture(t *testing.T) *decisionWaitGitFixture {
	t.Helper()
	fixture, persist, broker, binding, spec, offered := newCompiledCancellationFixture(t)
	bootstrap, err := fixture.mailbox.ReadChoreographyBootstrap(t.Context(), persist.opts.BootstrapOID, 1<<20, 1<<20)
	require.NoError(t, err)
	bindings := ChoreographyTaskBindings{Repositories: bootstrap.PinnedInputs.Repositories}
	broker.resolveBindings = func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		return bindings, nil
	}
	mock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: decisionWaitTestStart}})
	broker.decisionWaits.init(decisionWaitTestBound, mock, broker.expireDecisionWait)
	transport := &decisionWaitTransport{transportx: fixture.mailbox.remote}
	fixture.mailbox.remote = transport
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: spec.Task, Attempt: 1,
		Node: decisionWaitGitNodeA, Branch: spec.Branch, ExpectedOID: offered.AssignmentOID,
		ExpectedLedgerOID: offered.Cursor.OID, InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(),
		ProposalID: "decision-wait-claim"}
	completeChoreographyFixtureClaim(t, persist, &claim)
	return &decisionWaitGitFixture{mailbox: fixture, persist: persist, broker: broker, transport: transport,
		clock: mock, claim: claim}
}

// claimWhileStalled submits the claim under ctx while the remote stalls, and
// cancels or lets ctx expire once git is connected to it.
func (f *decisionWaitGitFixture) claimWhileStalled(t *testing.T, ctx context.Context, remote *decisionWaitStalledRemote,
	cancel context.CancelFunc) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := f.broker.AcceptClaim(ctx, f.claim)
		done <- err
	}()
	select {
	case <-remote.accepted:
	case <-time.After(decisionWaitGitWaitLimit):
		t.Fatal("git did not reach the stalled remote")
	}
	if cancel != nil {
		cancel()
	}
	select {
	case err := <-done:
		return err
	case <-time.After(decisionWaitGitWaitLimit):
		t.Fatal("the claim did not end with its request")
		return nil
	}
}

// TestDecisionWaitIgnoresACancelledRequestToRealGit: a node that goes away
// while the first node's git process is fetching from, or pushing to, the
// coordination repository kills that process; the claim fails, and no wait
// opens, whatever error the killed process left. A push killed this way is
// one of unknown outcome, handled as on the base. The first node's own
// shutdown cancels its requests the same way.
func TestDecisionWaitIgnoresACancelledRequestToRealGit(t *testing.T) {
	for name, stall := range map[string]func(*decisionWaitTransport, string){
		"mid-fetch": func(transport *decisionWaitTransport, url string) { transport.set(url, "") },
		"mid-push":  func(transport *decisionWaitTransport, url string) { transport.set("", url) },
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newDecisionWaitGitFixture(t)
			remote := newDecisionWaitStalledRemote(t)
			stall(fixture.transport, remote.url)
			ctx, cancel := context.WithCancel(t.Context())

			err := fixture.claimWhileStalled(t, ctx, remote, cancel)

			require.Error(t, err)
			assert.Equal(t, int32(decisionWaitNoneOpen), fixture.broker.decisionWaits.open.Load())
			assert.Equal(t, decisionWaitTestNoTimer, fixture.clock.TimerCount())
			fixture.clock.Advance(decisionWaitTestBound)
			assert.False(t, isUndecidedDecisionStop(fixture.broker.fault),
				"no bound stop; a push left unknown keeps its own handling: %v", fixture.broker.fault)
		})
	}
}

// TestDecisionWaitCountsADeadlineInsideRealGit: a request deadline that
// passes while the first node's git process is fetching from a coordination
// repository that does not answer is a failure of that repository: the wait
// opens, and the run ends at the bound.
func TestDecisionWaitCountsADeadlineInsideRealGit(t *testing.T) {
	fixture := newDecisionWaitGitFixture(t)
	remote := newDecisionWaitStalledRemote(t)
	fixture.transport.set(remote.url, "")
	ctx, cancel := context.WithTimeout(t.Context(), decisionWaitGitShortRequest)
	defer cancel()

	err := fixture.claimWhileStalled(t, ctx, remote, nil)

	require.Error(t, err)
	assert.Equal(t, int32(decisionWaitTestOneWait), fixture.broker.decisionWaits.open.Load())
	fixture.clock.Advance(decisionWaitTestBound)
	require.True(t, isUndecidedDecisionStop(fixture.broker.fault), "%v", fixture.broker.fault)
}

// TestDecisionWaitEndsTheRunWhenAResultsNodeGivesUp: a Result whose receipt
// lookup fails because the coordination repository cannot be listed opens
// its task's wait; when the node gives up and submits nothing more, the run
// ends at the bound, naming the repository without its credentials. A
// repository that recovers before the bound and stores the Result ends the
// wait instead.
func TestDecisionWaitEndsTheRunWhenAResultsNodeGivesUp(t *testing.T) {
	for name, isRecovered := range map[string]bool{"the node gives up": false, "the store recovers": true} {
		t.Run(name, func(t *testing.T) {
			fixture := newDecisionWaitGitFixture(t)
			receipt, err := fixture.broker.AcceptClaim(t.Context(), fixture.claim)
			require.NoError(t, err)
			require.True(t, receipt.Accepted)
			proposal, pack := decisionWaitResult(t, fixture, receipt)
			fixture.transport.set(filepath.Join(t.TempDir(), decisionWaitGitMissing), "")

			_, err = fixture.broker.AcceptResult(t.Context(), proposal, pack)

			require.Error(t, err)
			assert.Equal(t, int32(decisionWaitTestOneWait), fixture.broker.decisionWaits.open.Load())
			fixture.clock.Advance(decisionWaitTestStep)
			if isRecovered {
				fixture.transport.set("", "")
				_, err = pack.Seek(0, 0)
				require.NoError(t, err)
				accepted, err := fixture.broker.AcceptResult(t.Context(), proposal, pack)
				require.NoError(t, err)
				require.True(t, accepted.Accepted)
				fixture.clock.Advance(decisionWaitTestBound)
				require.NoError(t, fixture.broker.fault)
				return
			}
			fixture.clock.Advance(decisionWaitTestBound - decisionWaitTestStep)
			require.True(t, isUndecidedDecisionStop(fixture.broker.fault), "%v", fixture.broker.fault)
			assert.Contains(t, fixture.broker.fault.Error(), gitx.RedactURL(fixture.mailbox.endpoint))
		})
	}
}

// decisionWaitResult is the node's signed Result of its accepted claim, with
// its pack, checked against the claim as the first node checks it.
func decisionWaitResult(t *testing.T, f *decisionWaitGitFixture, receipt ChoreographyReceipt) (ChoreographyResultProposal,
	*os.File) {
	t.Helper()
	claim := f.claim
	result := Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindBuild, Run: claim.Run,
		Generation: claim.Generation, PlanDigest: claim.PlanDigest, Task: claim.Task, Attempt: claim.Attempt,
		Node: claim.Node, Branch: claim.Branch}, Assignment: receipt.OID, Status: StatusSucceeded}
	proposal, pack := prepareChoreographyFixturePickupResult(t, f.mailbox,
		choreographyFixturePickupResult{Claim: claim, Accepted: receipt, Result: result,
			ProposalID: "decision-wait-result"})
	f.persist.opts.VerifyResult = func(ctx context.Context, p ChoreographyResultProposal, result Result,
		store *gitx.LocalGitx) error {
		return f.mailbox.mailbox.VerifyChoreographyResultFromClaim(ctx,
			ChoreographyResultClaimProof{Proposal: p, Result: result, Store: store, MaxDocumentBytes: 1 << 20})
	}
	return proposal, pack
}

func TestDecisionWaitPreservesClaimWaitOnAStoredCancel(t *testing.T) {
	fixture := newDecisionWaitGitFixture(t)
	receipt, err := fixture.broker.AcceptClaim(t.Context(), fixture.claim)
	require.NoError(t, err)
	cause := newDecisionWaitGitFailure(t)
	_, isOpened, _ := fixture.broker.decisionWaits.fail(decisionFailure{
		key: decisionWaitKey{task: fixture.claim.Task, kind: decisionWaitKindClaim}, node: fixture.claim.Node, err: cause})
	require.True(t, isOpened)

	_, err = fixture.broker.CancelClaim(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: fixture.claim.ChoreographyRunBinding, Task: fixture.claim.Task,
		Branch: fixture.claim.Branch, Attempt: fixture.claim.Attempt, Node: fixture.claim.Node,
		AssignmentOID: receipt.AssignmentOID, ClaimOID: receipt.OID})

	require.NoError(t, err)
	assert.Equal(t, int32(decisionWaitTestOneWait), fixture.broker.decisionWaits.open.Load())
	fixture.clock.Advance(decisionWaitTestBound)
	require.True(t, isUndecidedDecisionStop(fixture.broker.fault))
	require.ErrorIs(t, fixture.broker.fault, cause)
}
