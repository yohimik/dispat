//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	offerRecoveryReadFailure  = "task ref listing was interrupted"
	offerRecoveryEpochFailure = "signed capacity epoch is temporarily unavailable"
	offerRecoveryPriorRun     = "prior-run"
	offerRecoverySavedSeen    = "saved-seen.json"
)

func TestSignedOfferRemainsVisibleThroughReadCapacityAndReplayFailures(t *testing.T) {
	ctx := t.Context()
	canonical := newMailboxFixture(t)
	header := reservationHeader("")
	header.Branch = FormatChoreographyTaskBranch(header.Run, header.Task)
	reservation, err := prepareTestReservation(ctx, canonical.mailbox, &Reservation{Header: header})
	require.NoError(t, err)
	header.Node = explicitOfferWorkerName
	assignment := Assignment{Header: header, Weight: explicitOfferWorkerCapacity}
	assignmentOID, err := canonical.mailbox.PrepareAssignmentOnReservation(ctx, &assignment, reservation)
	require.NoError(t, err)
	slotHeader := header
	slotHeader.Kind = KindSlot
	slotHeader.Branch = FormatSlotBranch(header.Node, header.Run, explicitOfferSlotIndex)
	inert, err := canonical.mailbox.PrepareSlotNotice(ctx, &SlotNotice{Header: slotHeader}, "")
	require.NoError(t, err)
	slotOID, err := canonical.mailbox.PrepareSlotNotice(ctx, &SlotNotice{Header: slotHeader,
		Sequence: explicitOfferActiveSlotSequence, TaskBranch: header.Branch, AssignmentOID: assignmentOID}, inert)
	require.NoError(t, err)
	require.NoError(t, canonical.git.PushCreateAtomic(ctx, canonical.endpoint, []gitx.CreateRef{
		{Branch: header.Branch, OID: assignmentOID}, {Branch: slotHeader.Branch, OID: slotOID},
	}))

	peer := canonical.second(t)
	binding := testReturnBinding()
	binding.Run, binding.Generation, binding.PlanDigest = header.Run, header.Generation, header.PlanDigest
	replay := newWorkerReplayRecord(t)
	require.NoError(t, replay.Record(offerRecoveryPriorRun, header.Task, header.Attempt, time.Now()))
	client := &fakeWorkerReturn{}
	w := &Worker{Node: header.Node, Mailbox: peer.mailbox, ReturnSigner: peer.signer, Log: zerolog.Nop(),
		slots: make(chan struct{}, explicitOfferWorkerCapacity), Seen: replay, isStorePrepared: true,
		Report:         NodeReport{Limits: TransferLimits{MaxManifestBytes: explicitOfferMaximumManifestBytes}},
		returnChannels: map[string]*workerReturnChannel{header.Run: {binding: binding, client: client}}}
	var claims []ChoreographyClaimProposal
	client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		claims = append(claims, proposal)
		receipt := refusedReturnClaim(t, binding, proposal)
		receipt.RefusalReason = ChoreographyRefusalTerminal
		return receipt, nil
	}

	transport := peer.mailbox.remote
	readErr := errors.New(offerRecoveryReadFailure)
	peer.mailbox.remote = &nodeSlotTaskRefFault{transportx: transport,
		pattern: nodeSlotColdHeadRefPrefix + header.Branch, err: readErr}
	progress, err := w.inspectMailbox(ctx)
	require.ErrorIs(t, err, readErr)
	require.False(t, progress)
	require.Empty(t, claims)
	require.Empty(t, w.slots)

	peer.mailbox.remote = transport
	epochErr := errors.New(offerRecoveryEpochFailure)
	client.poll = func(request ChoreographyEventRequest) (ChoreographyEventPage, error) {
		require.Equal(t, binding, request.ChoreographyRunBinding)
		return ChoreographyEventPage{}, epochErr
	}
	progress, err = w.inspectMailbox(ctx)
	require.ErrorIs(t, err, epochErr)
	require.False(t, progress)
	require.Empty(t, claims)
	require.Empty(t, w.slots)

	client.poll = nil
	saved := filepath.Join(filepath.Dir(replay.path), offerRecoverySavedSeen)
	require.NoError(t, os.Rename(replay.path, saved))
	require.NoError(t, os.Mkdir(replay.path, nodeSlotPrivateDirectoryMode))
	progress, err = w.inspectMailbox(ctx)
	require.Error(t, err)
	require.False(t, progress)
	require.Empty(t, claims)
	require.Empty(t, w.slots)
	require.Empty(t, w.pendingReturn)

	require.NoError(t, os.Remove(replay.path))
	require.NoError(t, os.Rename(saved, replay.path))
	w.slots <- struct{}{}
	progress, err = w.inspectMailbox(ctx)
	require.NoError(t, err)
	require.False(t, progress)
	require.Empty(t, claims)
	<-w.slots

	progress, err = w.inspectMailbox(ctx)
	require.NoError(t, err)
	require.False(t, progress)
	require.Len(t, claims, 1)
	require.Equal(t, binding, claims[0].ChoreographyRunBinding)
	require.Equal(t, assignmentOID, claims[0].ExpectedOID)
	require.Equal(t, header.Branch, claims[0].Branch)
	require.Empty(t, w.slots)
	require.Empty(t, w.pendingReturn)
	reloaded, err := LoadSeenSet(replay.path, time.Now())
	require.NoError(t, err)
	require.True(t, reloaded.IsSeen(offerRecoveryPriorRun, header.Task, header.Attempt))
	require.False(t, reloaded.IsSeen(header.Run, header.Task, header.Attempt))
	progress, err = w.inspectMailbox(ctx)
	require.NoError(t, err)
	require.False(t, progress)
	require.Len(t, claims, 1)
}
