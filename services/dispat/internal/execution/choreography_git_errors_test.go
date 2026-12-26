// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	choreographyGitErrorsListing      = "ListRemoteHeads"
	choreographyGitErrorsAtomicPush   = "PushAtomicAdvances"
	choreographyGitErrorsFetch        = "FetchRefs"
	choreographyGitErrorsNoEarlyCalls = 0
	choreographyGitErrorsNode         = "node-a"
	choreographyGitErrorsProposal     = "refused-claim"
	choreographyGitErrorsOtherBranch  = "dispat/other-branch"
	choreographyGitErrorsBadReason    = "no-such-reason"
	choreographyGitErrorsOtherTip     = "0000000000000000000000000000000000000001"
)

var (
	choreographyGitErrorsVerifyCause = errors.New("this process is no longer the first node")
	choreographyGitErrorsRemoteCause = errors.New("the remote hung up")
)

// choreographyGitErrorsTransport fails one transport operation from its
// (after+1)th call on and answers every other one from the real remote.
type choreographyGitErrorsTransport struct {
	transportx
	failing string
	after   int
	calls   map[string]int
}

func (t *choreographyGitErrorsTransport) fail(name string) error {
	t.calls[name]++
	if name != t.failing || t.calls[name] <= t.after {
		return nil
	}
	return fmt.Errorf("transport %s: %w", name, choreographyGitErrorsRemoteCause)
}

func (t *choreographyGitErrorsTransport) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	if err := t.fail(choreographyGitErrorsListing); err != nil {
		return nil, err
	}
	return t.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (t *choreographyGitErrorsTransport) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	if err := t.fail(choreographyGitErrorsListing); err != nil {
		return nil, err
	}
	return t.transportx.ListRemoteHeadsExact(ctx, remote, branches)
}

func (t *choreographyGitErrorsTransport) PushAtomicAdvances(ctx context.Context, remote string,
	refs []gitx.BranchAdvance) error {
	if err := t.fail(choreographyGitErrorsAtomicPush); err != nil {
		return err
	}
	return t.transportx.PushAtomicAdvances(ctx, remote, refs)
}

func (t *choreographyGitErrorsTransport) FetchRefs(ctx context.Context, remote string, branches []string) error {
	if err := t.fail(choreographyGitErrorsFetch); err != nil {
		return err
	}
	return t.transportx.FetchRefs(ctx, remote, branches)
}

// choreographyGitErrorsInstall puts a failing transport under the persist's
// mailbox until the test ends.
func choreographyGitErrorsInstall(t *testing.T, persist *GitChoreographyPersist, failing string,
	after int) *choreographyGitErrorsTransport {
	t.Helper()
	mailbox := persist.opts.Mailbox
	real := mailbox.remote
	fault := &choreographyGitErrorsTransport{transportx: real, failing: failing, after: after,
		calls: make(map[string]int)}
	mailbox.remote = fault
	t.Cleanup(func() { mailbox.remote = real })
	return fault
}

func TestChoreographyGitErrorsUnverifiedFirstNodeWritesNothing(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t)
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	persist.opts.VerifyFirst = func(context.Context) error {
		return fmt.Errorf("verifying: %w", choreographyGitErrorsVerifyCause)
	}
	ctx := t.Context()
	tests := []struct {
		name  string
		write func() error
	}{
		{name: "drain", write: func() error {
			_, err := persist.PersistDrain(ctx, ChoreographyDrainProposal{}, ChoreographyRuntimeNode{})
			return err
		}},
		{name: "local outcome", write: func() error {
			_, err := persist.PersistLocalOutcome(ctx, ChoreographyLocalOutcome{})
			return err
		}},
		{name: "frame ready", write: func() error {
			return persist.PersistFrameReady(ctx, ChoreographyFrameReadyRequest{})
		}},
		{name: "refusal", write: func() error {
			_, err := persist.PersistRefusal(ctx, ChoreographyClaimProposal{}, ChoreographyRefusalCapacity)
			return err
		}},
		{name: "cancel", write: func() error {
			_, err := persist.PersistCancel(ctx, ChoreographyCancellation{})
			return err
		}},
		{name: "ack", write: func() error {
			_, err := persist.PersistAck(ctx, ChoreographyAckProposal{})
			return err
		}},
		{name: "decision", write: func() error {
			_, err := persist.PersistDecision(ctx, ChoreographyDecision{})
			return err
		}},
		{name: "blocked", write: func() error {
			_, err := persist.PersistBlocked(ctx, ChoreographyBlockedOutcome{})
			return err
		}},
		{name: "stop claims", write: func() error {
			_, err := persist.StopClaims(ctx)
			return err
		}},
		{name: "seal", write: func() error {
			_, err := persist.SealRun(ctx, false)
			return err
		}},
		{name: "join", write: func() error {
			_, err := persist.PersistJoin(ctx, ChoreographyJoinProposal{})
			return err
		}},
		{name: "no claim", write: func() error {
			_, err := persist.PersistNoClaim(ctx, ChoreographyNoClaimOutcome{})
			return err
		}},
		{name: "no-claim package settlement", write: func() error {
			return persist.PersistNoClaimPackageSettlement(ctx, spec.Task, spec.ReservationOID, "")
		}},
		{name: "pickup contact loss", write: func() error {
			return persist.PersistPickupContactLost(ctx, ChoreographyPickupContactLoss{})
		}},
		{name: "pickup settlement", write: func() error {
			_, err := persist.PersistPickupSettlement(ctx, ChoreographyPickupSettlement{})
			return err
		}},
		{name: "task package settlement transaction", write: func() error {
			_, err := persist.PersistTaskPackageSettlementTransaction(ctx, ChoreographySettlementTransaction{})
			return err
		}},
		{name: "task package settlement", write: func() error {
			return persist.PersistTaskPackageSettlement(ctx, ChoreographyTaskPackageSettlement{})
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorIs(t, test.write(), choreographyGitErrorsVerifyCause)
			require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
		})
	}
}

func TestChoreographyGitErrorsUnreadableLedgerStopsEveryWrite(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: "build", Package: "core"})
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	proposal := choreographyGitErrorsClaim(t, persist, spec)
	ctx := t.Context()
	tests := []struct {
		name  string
		write func() error
	}{
		{name: "ledger head", write: func() error {
			_, err := persist.LedgerHead(ctx)
			return err
		}},
		{name: "stop claims", write: func() error {
			_, err := persist.StopClaims(ctx)
			return err
		}},
		{name: "seal", write: func() error {
			_, err := persist.SealRun(ctx, false)
			return err
		}},
		{name: "no claim", write: func() error {
			_, err := persist.PersistNoClaim(ctx, ChoreographyNoClaimOutcome{})
			return err
		}},
		{name: "no-claim package settlement", write: func() error {
			return persist.PersistNoClaimPackageSettlement(ctx, spec.Task, spec.ReservationOID, "")
		}},
		{name: "refusal", write: func() error {
			_, err := persist.PersistRefusal(ctx, proposal, ChoreographyRefusalCapacity)
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			choreographyGitErrorsInstall(t, persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
			require.ErrorIs(t, test.write(), choreographyGitErrorsRemoteCause)
		})
	}
	require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
	after, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, head, after, "a failed listing leaves the replayed ledger as it was")
}

// choreographyGitErrorsClaim is a complete claim proposal for spec at the
// current ledger head.
func choreographyGitErrorsClaim(t *testing.T, persist *GitChoreographyPersist,
	spec ChoreographyTaskSpec) ChoreographyClaimProposal {
	t.Helper()
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: persist.opts.Binding, Task: spec.Task,
		Attempt: 1, Node: choreographyGitErrorsNode, Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		ProposalID: choreographyGitErrorsProposal}
	completeChoreographyFixtureClaim(t, persist, &claim)
	return claim
}

func TestChoreographyGitErrorsRefusalNeedsAValidCanonicalProposal(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t)
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	valid := choreographyGitErrorsClaim(t, persist, spec)
	otherBranch := valid
	otherBranch.Branch = choreographyGitErrorsOtherBranch
	otherTip := valid
	otherTip.ExpectedOID = choreographyGitErrorsOtherTip
	tests := []struct {
		name     string
		proposal ChoreographyClaimProposal
		reason   string
		want     string
	}{
		{name: "incomplete proposal", proposal: ChoreographyClaimProposal{},
			reason: ChoreographyRefusalCapacity, want: "execution:"},
		{name: "unknown reason", proposal: valid, reason: choreographyGitErrorsBadReason,
			want: choreographyGitInvalidRefusalReasonError},
		{name: "branch of no canonical task", proposal: otherBranch, reason: ChoreographyRefusalCapacity,
			want: choreographyGitRefusalNamesNoCanonicalTaskRefError},
		{name: "task ref elsewhere than proposed", proposal: otherTip, reason: ChoreographyRefusalCapacity,
			want: choreographyGitRefusalCannotFenceAnInconsistentTaskRefError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := persist.PersistRefusal(t.Context(), test.proposal, test.reason)
			require.ErrorContains(t, err, test.want)
			require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
		})
	}
}

func TestChoreographyGitErrorsStoppedRefusalFencesOnlyTheExactTip(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t)
	valid := choreographyGitErrorsClaim(t, persist, spec)
	_, err := persist.StopClaims(t.Context())
	require.NoError(t, err)
	stopped, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	otherTip := valid
	otherTip.ExpectedOID = choreographyGitErrorsOtherTip
	_, err = persist.PersistRefusal(t.Context(), otherTip, ChoreographyRefusalStopping)
	require.ErrorContains(t, err, choreographyGitStoppedRefusalCannotFenceAnInconsistentTaskRefError)
	require.Equal(t, stopped.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))

	choreographyGitErrorsInstall(t, persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
	_, err = persist.PersistRefusal(t.Context(), valid, ChoreographyRefusalStopping)
	require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	require.Equal(t, stopped.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
}

func TestChoreographyGitErrorsStoppedRefusalAnswersItsRetryFromTheLedger(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t)
	valid := choreographyGitErrorsClaim(t, persist, spec)
	_, err := persist.StopClaims(t.Context())
	require.NoError(t, err)
	first, err := persist.PersistRefusal(t.Context(), valid, ChoreographyRefusalStopping)
	require.NoError(t, err)
	require.True(t, first.Refused)
	require.Equal(t, ChoreographyRefusalStopping, first.RefusalReason)
	fence := remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch)
	retry, err := persist.PersistRefusal(t.Context(), valid, ChoreographyRefusalStopping)
	require.NoError(t, err)
	require.Equal(t, first.ProposalDigest, retry.ProposalDigest)
	require.True(t, retry.Refused)
	require.Equal(t, fence, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch),
		"a retried refusal appends no second event")
}

func TestChoreographyGitErrorsConstructorRefusesIncompleteOptions(t *testing.T) {
	_, persist, _, spec := newChoreographyLedgerFixture(t)
	base := persist.opts
	mutate := func(change func(*GitChoreographyOptions)) GitChoreographyOptions {
		opts := base
		opts.Tasks = append([]ChoreographyTaskSpec(nil), base.Tasks...)
		opts.Templates = append([]ChoreographyCompiledTemplate(nil), base.Templates...)
		change(&opts)
		return opts
	}
	local := spec
	local.LocalAuthority = true
	unbudgeted := spec
	unbudgeted.Budget = ""
	tests := []struct {
		name string
		opts GitChoreographyOptions
		want string
	}{
		{name: "no ledger root", opts: mutate(func(o *GitChoreographyOptions) { o.Ledger.OID = "" }),
			want: choreographyGitIncompleteFirstNodeGitPersistenceError},
		{name: "duplicate template", opts: mutate(func(o *GitChoreographyOptions) {
			o.Templates = append(o.Templates, o.Templates[0])
		}), want: choreographyGitDuplicateOrEmptyPersistedCompiledTemplateError},
		{name: "local task without one eligible node", opts: mutate(func(o *GitChoreographyOptions) {
			o.Tasks = []ChoreographyTaskSpec{local}
		}), want: choreographyGitInvalidLocalAuthorityTaskSpecificationError},
		{name: "task without a budget", opts: mutate(func(o *GitChoreographyOptions) {
			o.Tasks = []ChoreographyTaskSpec{unbudgeted}
		}), want: choreographyGitInvalidFirstNodeTaskSpecificationError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			persist, err := NewGitChoreographyPersist(test.opts)
			require.ErrorContains(t, err, test.want)
			require.Nil(t, persist)
		})
	}
}

func TestChoreographyGitErrorsPackageOutcomeOnlyAtTaskFinality(t *testing.T) {
	packaged := ChoreographyTaskSpec{Task: "build", Package: "core"}
	recording := packaged
	recording.Recording = true
	tests := []struct {
		name  string
		check ChoreographyPackageOutcomeCheck
		want  string
	}{
		{name: "task without a package", check: ChoreographyPackageOutcomeCheck{
			Outcome: choreographyGitOutcomeFailed}, want: choreographyGitPackageOutcomeIsNotAtTaskFinalityError},
		{name: "retry", check: ChoreographyPackageOutcomeCheck{Task: packaged,
			Outcome: choreographyGitOutcomeFailed, Retry: true}, want: choreographyGitPackageOutcomeIsNotAtTaskFinalityError},
		{name: "published without recording", check: ChoreographyPackageOutcomeCheck{Task: packaged,
			Outcome: choreographyGitOutcomePublished, Succeeded: true},
			want: choreographyGitPublishedOutcomeRequiresSuccessfulRecordingTaskError},
		{name: "record blocked after success", check: ChoreographyPackageOutcomeCheck{Task: recording,
			Outcome: choreographyGitOutcomeRecordBlocked, Succeeded: true},
			want: choreographyGitRecordBlockedOutcomeRequiresFailedRecordingTaskError},
		{name: "failed after success", check: ChoreographyPackageOutcomeCheck{Task: packaged,
			Outcome: choreographyGitOutcomeFailed, Succeeded: true}, want: choreographyGitDeadPackageOutcomeRequiresFailedTaskError},
		{name: "unknown outcome", check: ChoreographyPackageOutcomeCheck{Task: packaged,
			Outcome: choreographyGitErrorsBadReason}, want: choreographyGitErrorsBadReason},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorContains(t, validateChoreographyPackageOutcome(test.check), test.want)
		})
	}
	require.NoError(t, validateChoreographyPackageOutcome(ChoreographyPackageOutcomeCheck{Task: recording,
		Outcome: choreographyGitOutcomePublished, Succeeded: true}))
}

func TestChoreographyGitErrorsMalformedWritesLeaveTheLedger(t *testing.T) {
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: "build", Package: "core"})
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	ctx := t.Context()
	plumbing := gitx.NewPlumbing(fixture.git)
	empty := plumbing.CommitTree(ctx, plumbing.MakeTree(ctx, nil), nil, "not-a-result")
	require.NoError(t, plumbing.Err())
	ackOID, err := fixture.mailbox.commitMessage(ctx, MessageAck, []byte(`{}`), []string{spec.ReservationOID}, nil)
	require.NoError(t, err)
	resultOID, err := fixture.mailbox.commitMessage(ctx, choreographyResultKind, []byte(`{}`), []string{spec.ReservationOID}, nil)
	require.NoError(t, err)
	claim := choreographyGitErrorsClaim(t, persist, spec)
	decision := ChoreographyDecision{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: 1, Node: choreographyGitErrorsNode, ResultOID: empty}
	withDecision := func(change func(*ChoreographyDecision)) func() error {
		d := decision
		change(&d)
		return func() error {
			_, err := persist.PersistDecision(ctx, d)
			return err
		}
	}
	cancellation := ChoreographyCancellation{ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: 1, Node: choreographyGitErrorsNode, AssignmentOID: empty, ClaimOID: empty}
	tests := []struct {
		name  string
		write func() error
		want  string
	}{
		{name: "incomplete decision", write: withDecision(func(d *ChoreographyDecision) { d.Node = "" }),
			want: choreographyGitInvalidTaskDecisionError},
		{name: "decision on another branch", write: withDecision(func(d *ChoreographyDecision) {
			d.Branch = choreographyGitErrorsOtherBranch
		}), want: choreographyGitDecisionNamesNoCanonicalTaskRefError},
		{name: "retry with a package outcome", write: withDecision(func(d *ChoreographyDecision) {
			d.Retry, d.PackageOutcome = true, choreographyGitOutcomeFailed
		}), want: choreographyGitPackageOutcomeIsNotAtTaskFinalityError},
		{name: "decision on an unknown result", write: withDecision(func(d *ChoreographyDecision) {
			d.ResultOID = choreographyGitErrorsOtherTip
		}), want: "execution:"},
		{name: "retry past the last attempt", write: withDecision(func(d *ChoreographyDecision) {
			d.Retry = true
		}), want: choreographyGitInvalidTaskDecisionError},
		{name: "decision on neither result nor ack", write: withDecision(func(d *ChoreographyDecision) {}),
			want: choreographyGitDecisionNamesNoSettledResultOrAcknowledgementError},
		{name: "decision on an ack without output", write: withDecision(func(d *ChoreographyDecision) {
			d.ResultOID = ackOID
		}), want: "execution:"},
		{name: "decision on a result without outputs", write: withDecision(func(d *ChoreographyDecision) {
			d.ResultOID = resultOID
		}), want: "execution:"},
		{name: "incomplete ack", write: func() error {
			_, err := persist.PersistAck(ctx, ChoreographyAckProposal{})
			return err
		}, want: choreographyGitInvalidCancellationAcknowledgementError},
		{name: "ack of a reservation", write: func() error {
			_, err := persist.PersistAck(ctx, ChoreographyAckProposal{ChoreographyRunBinding: binding,
				Task: spec.Task, Attempt: 1, Node: choreographyGitErrorsNode, Branch: spec.Branch,
				CancelOID: spec.ReservationOID, AssignmentOID: empty, ProposalID: choreographyGitErrorsProposal})
			return err
		}, want: choreographyGitExpectedASignedCancellationError},
		{name: "incomplete blocked outcome", write: func() error {
			_, err := persist.PersistBlocked(ctx, ChoreographyBlockedOutcome{})
			return err
		}, want: choreographyGitInvalidBlockedTaskOutcomeError},
		{name: "blocked unknown task", write: func() error {
			_, err := persist.PersistBlocked(ctx, ChoreographyBlockedOutcome{ChoreographyRunBinding: binding,
				Task: choreographyGitErrorsProposal, Attempt: 1, Package: "core", BlockedBy: "core"})
			return err
		}, want: choreographyGitBlockedTaskDoesNotMatchPlannedPackageOutcomeError},
		{name: "blocked without a predecessor", write: func() error {
			_, err := persist.PersistBlocked(ctx, ChoreographyBlockedOutcome{ChoreographyRunBinding: binding,
				Task: spec.Task, Attempt: 1, Package: spec.Package, BlockedBy: choreographyGitErrorsProposal,
				PackageOutcome: choreographyGitOutcomeSkipped})
			return err
		}, want: choreographyGitBlockedTaskHasNoExactTaskRefPredecessorError},
		{name: "cancellation of another branch", write: func() error {
			c := cancellation
			c.Branch = choreographyGitErrorsOtherBranch
			_, err := persist.PersistCancel(ctx, c)
			return err
		}, want: choreographyGitInvalidCompiledCancellationError},
		{name: "cancellation without a reply deadline", write: func() error {
			_, err := persist.PersistCancel(ctx, cancellation)
			return err
		}, want: choreographyGitInvalidCompiledCancellationError},
		{name: "outcome of a task without local authority", write: func() error {
			_, err := persist.PersistLocalOutcome(ctx, ChoreographyLocalOutcome{})
			return err
		}, want: choreographyGitInvalidLocalAuthorityOutcomeError},
		{name: "incomplete ready frame", write: func() error {
			return persist.PersistFrameReady(ctx, ChoreographyFrameReadyRequest{TaskID: spec.Task})
		}, want: choreographyGitReadyFrameNamesNoCanonicalTaskOrInputError},
		{name: "incomplete claim", write: func() error {
			_, err := persist.PersistClaim(ctx, ChoreographyClaimProposal{})
			return err
		}, want: "execution:"},
		{name: "claim on another branch", write: func() error {
			c := claim
			c.Branch = choreographyGitErrorsOtherBranch
			_, err := persist.PersistClaim(ctx, c)
			return err
		}, want: choreographyGitClaimNamesNoTaskInTheCompleteSignedGraphRootError},
		{name: "result without a payload", write: func() error {
			_, err := persist.PersistResult(ctx, ChoreographyResultProposal{}, nil)
			return err
		}, want: "execution:"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorContains(t, test.write(), test.want)
			require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
			require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, fixture, spec.Branch))
		})
	}
	t.Run("ready frame on an unreadable ledger", func(t *testing.T) {
		choreographyGitErrorsInstall(t, persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
		err := persist.PersistFrameReady(ctx, ChoreographyFrameReadyRequest{TaskID: spec.Task, Attempt: 1,
			TaskOID: spec.ReservationOID, InputsDigest: spec.InputsDigest})
		require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	})
}

func TestChoreographyGitErrorsReceiptLookupRefusesAForgedTaskRef(t *testing.T) {
	fixture, persist, _, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	claim := choreographyGitErrorsClaim(t, persist, spec)
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	other, err := NewSigner(choreographyLedgerErrorsOtherSecret)
	require.NoError(t, err)
	message := func(signer *Signer, kind MessageKind, document string, parents ...string) string {
		oid, err := formatMessageCommit(ctx, fixture.git, signer, kind, []byte(document), parents, nil)
		require.NoError(t, err)
		return oid
	}
	reservation := spec.ReservationOID
	reused := `{"proposalId":"` + claim.ProposalID + `"}`
	tests := []struct {
		name string
		tip  string
		want string
	}{
		{name: "claim signed by another key", tip: message(other, choreographyClaimKind, `{}`, reservation),
			want: "the message was rejected (signature)"},
		{name: "claim that is no object", tip: message(fixture.signer, choreographyClaimKind, `[1]`, reservation),
			want: "cannot unmarshal"},
		{name: "proposal identity reused by a result", tip: message(fixture.signer, choreographyResultKind,
			reused, reservation), want: choreographyGitProposalIdReusedForAnotherMessageKindError},
		{name: "ledger record on a task ref", tip: message(fixture.signer, choreographyLedgerKind, `{}`, reservation),
			want: "execution: task ref carries unexpected state"},
		{name: "chain without the reservation", tip: message(fixture.signer, choreographyClaimKind, `{}`),
			want: choreographyGitTaskReceiptChainMissesCanonicalReservationError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.NoError(t, fixture.git.PushAdvance(ctx, fixture.endpoint, test.tip, spec.Branch, reservation))
			defer func() {
				require.NoError(t, fixture.git.PushAdvance(ctx, fixture.endpoint, reservation, spec.Branch, test.tip))
			}()
			receipt, found, err := persist.LookupReceipt(ctx, query)
			require.ErrorContains(t, err, test.want)
			require.False(t, found)
			require.False(t, receipt.Accepted)
		})
	}
}
