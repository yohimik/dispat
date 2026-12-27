//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	compiledResumeJoinReadFailure   = "the signed join head could not be read"
	compiledResumeJoinReplyLost     = "the accepted join reply did not reach the worker"
	compiledResumeJoinLookupFailure = "the signed join receipt was temporarily unreadable"
	compiledResumeJoinWrongDigest   = "digest-for-another-join"
	compiledResumeJoinWrongMember   = "replacement-authority"
	compiledResumeJoinFirstLookup   = 1
	compiledResumeJoinMissingLookup = 2
	compiledResumeJoinBadDigest     = 3
	compiledResumeJoinBadAuthority  = 4
	compiledResumeJoinSubmissions   = 5
	compiledResumeJoinReads         = 2
	compiledResumeCapacity          = 1
	compiledResumeNoticeSlot        = 0
	compiledResumeGeneration        = "retired-generation"
	compiledResumeReference         = "unavailable-reference"
	compiledResumeWrongGraph        = "another-complete-root"
	compiledResumeAuthority         = "another-physical-authority"
	compiledResumeNodeOS            = "linux"
	compiledResumeNodeArch          = "amd64"
)

type compiledResumeJoinTransport struct {
	fakeWorkerReturn
	submit func(context.Context, ChoreographyJoinProposal) (ChoreographyJoinReceipt, error)
	lookup func(context.Context, ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error)
}

func (c *compiledResumeJoinTransport) SubmitJoin(ctx context.Context,
	proposal ChoreographyJoinProposal) (ChoreographyJoinReceipt, error) {
	return c.submit(ctx, proposal)
}

func (c *compiledResumeJoinTransport) LookupJoin(ctx context.Context,
	query ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error) {
	return c.lookup(ctx, query)
}

func TestCompiledJoinRecoversTheExactSignedMembershipAfterALostReply(t *testing.T) {
	ctx := t.Context()
	fixture := newChoreographyMembershipErrorsSetup(t)
	graph, persist := fixture.graph, fixture.persist
	baseline := fixture.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		compiledResumeReference, graph.complete, fixture.late)
	headError := errors.New(compiledResumeJoinReadFailure)
	lookupError := errors.New(compiledResumeJoinLookupFailure)
	var reads, lookups, submissions int
	var sent ChoreographyJoinProposal
	var signed ChoreographyJoinReceipt
	client := &compiledResumeJoinTransport{
		fakeWorkerReturn: fakeWorkerReturn{pollWithContext: func(ctx context.Context,
			request ChoreographyEventRequest) (ChoreographyEventPage, error) {
			reads++
			require.Equal(t, graph.binding, request.ChoreographyRunBinding)
			if reads == compiledResumeJoinFirstLookup {
				return ChoreographyEventPage{}, headError
			}
			head, err := persist.LedgerHead(ctx)
			return ChoreographyEventPage{Head: head}, err
		}},
		submit: func(ctx context.Context, proposal ChoreographyJoinProposal) (ChoreographyJoinReceipt, error) {
			submissions++
			if submissions == compiledResumeJoinFirstLookup {
				sent = proposal
				accepted, err := persist.PersistJoin(ctx, proposal)
				require.NoError(t, err)
				require.True(t, accepted.Accepted)
				signed = accepted
			} else {
				require.Equal(t, sent, proposal, "an unreadable reply cannot change the signed join request")
			}
			return ChoreographyJoinReceipt{}, errors.New(compiledResumeJoinReplyLost)
		},
		lookup: func(ctx context.Context, query ChoreographyJoinReceiptQuery) (ChoreographyJoinReceipt, bool, error) {
			lookups++
			want, err := FormatChoreographyJoinReceiptQuery(sent)
			require.NoError(t, err)
			require.Equal(t, want, query)
			switch lookups {
			case compiledResumeJoinFirstLookup:
				return ChoreographyJoinReceipt{}, false, lookupError
			case compiledResumeJoinMissingLookup:
				return ChoreographyJoinReceipt{}, false, nil
			case compiledResumeJoinBadDigest:
				wrong := signed
				wrong.RequestDigest = compiledResumeJoinWrongDigest
				return wrong, true, nil
			case compiledResumeJoinBadAuthority:
				wrong := signed
				wrong.Member.AuthorityID = compiledResumeJoinWrongMember
				return wrong, true, nil
			default:
				return persist.LookupJoinReceipt(ctx, query)
			}
		},
	}
	worker := &Worker{Node: baseline.Node, Endpoint: baseline.Endpoint, JoinIdentityKey: fixture.late,
		Report: baseline.Report, Log: zerolog.Nop()}
	run := &workerCompiledRun{binding: graph.binding, bootstrapOID: graph.bootstrap, rootOID: graph.root,
		bootstrap: RunBootstrap{AlgorithmVersion: ChoreographyGraphAlgorithmVersion}, carrier: graph.carrier,
		channel: &workerReturnChannel{client: client}, joining: true}

	progress, err := worker.joinCompiledRun(ctx, run)
	require.ErrorIs(t, err, headError)
	require.False(t, progress)
	require.Nil(t, run.joinProposal)
	require.Zero(t, submissions)
	for _, want := range []error{lookupError, nil, errors.New(compiledNoticeIdentityError), errors.New(compiledNoticeIdentityError)} {
		progress, err = worker.joinCompiledRun(ctx, run)
		if want == nil {
			require.NoError(t, err)
		} else {
			require.EqualError(t, err, want.Error())
		}
		require.False(t, progress)
		require.True(t, run.joining)
		require.Nil(t, run.frontier)
		require.Equal(t, sent, *run.joinProposal)
	}

	progress, err = worker.joinCompiledRun(ctx, run)
	require.NoError(t, err)
	require.True(t, progress)
	require.Equal(t, compiledResumeJoinReads, reads)
	require.Equal(t, compiledResumeJoinSubmissions, submissions)
	require.False(t, run.joining)
	require.Nil(t, run.joinProposal)
	require.NotNil(t, run.frontier)
	require.Equal(t, signed.Member, run.member)
	require.Equal(t, signed.Cursor.OID, run.membershipEpoch)
	require.Equal(t, signed.Cursor.OID, fixture.ledgerTip(t))
}

func TestCompiledNoticeInstallsOnlyItsExactRunAndPhysicalAuthority(t *testing.T) {
	ctx := t.Context()
	slots, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t), workerCompiledChannelTestNode, compiledResumeCapacity)
	require.NoError(t, err)
	fixture, persist, binding, spec := newChoreographyLedgerFixtureWithAuthority(t, slots.AuthorityID())
	peer := fixture.second(t)
	branch := FormatSlotBranch(workerCompiledChannelTestNode, binding.Run, compiledResumeNoticeSlot)
	head := gitx.RemoteHead{Name: branch}
	notice := SlotNotice{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: KindSlot,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Node: workerCompiledChannelTestNode, Branch: branch}, Sequence: choreographyActivatedSlotSequence,
		BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID}
	limits := TransferLimits{MaxManifestBytes: workerPickupTestDocumentLimit, MaxPackBytes: workerPickupTestDocumentLimit}
	worker := &Worker{Node: notice.Node, Endpoint: fixture.endpoint, Log: zerolog.Nop(),
		Mailbox: peer.mailbox, NodeSlots: slots, ReturnSigner: peer.signer,
		Report: NodeReport{AuthorityID: slots.AuthorityID(), Capacity: compiledResumeCapacity,
			OS: compiledResumeNodeOS, Arch: compiledResumeNodeArch, Limits: limits}}
	t.Cleanup(worker.closeReturnChannels)
	_, err = peer.mailbox.Reread(ctx, spec.Branch)
	require.NoError(t, err, "the carrier piggybacks on a fetched task root")

	for _, test := range []struct {
		name   string
		mutate func(*SlotNotice)
	}{
		{compiledResumeGeneration, func(notice *SlotNotice) { notice.Generation = compiledResumeGeneration }},
		{compiledResumeWrongGraph, func(notice *SlotNotice) { notice.GraphRootOID = notice.BootstrapOID }},
	} {
		t.Run(test.name, func(t *testing.T) {
			wrong := notice
			test.mutate(&wrong)
			progress, err := worker.handleCompiledNotice(ctx, head, wrong)
			require.EqualError(t, err, compiledNoticeIdentityError)
			require.False(t, progress)
			require.Empty(t, worker.compiledRuns)
			require.Empty(t, worker.returnChannels)
		})
	}
	worker.Report.AuthorityID = compiledResumeAuthority
	progress, err := worker.handleCompiledNotice(ctx, head, notice)
	require.EqualError(t, err, compiledNoticeIdentityError)
	require.False(t, progress)
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)
	worker.Report.AuthorityID = slots.AuthorityID()

	progress, err = worker.handleCompiledNotice(ctx, head, notice)
	require.NoError(t, err)
	require.True(t, progress)
	installed := worker.compiledRuns[notice.Run]
	require.NotNil(t, installed)
	require.Equal(t, notice.GraphRootOID, installed.rootOID)
	require.Same(t, installed.channel, worker.returnChannels[notice.Run])
	wrong := notice
	wrong.GraphRootOID = notice.BootstrapOID
	progress, err = worker.handleCompiledNotice(ctx, head, wrong)
	require.EqualError(t, err, compiledNoticeIdentityError)
	require.False(t, progress)
	require.Same(t, installed, worker.compiledRuns[notice.Run])
	require.Same(t, installed.channel, worker.returnChannels[notice.Run])
	held, err := slots.Held(ctx)
	require.NoError(t, err)
	require.Empty(t, held, "opening a notice does not claim work")
}
