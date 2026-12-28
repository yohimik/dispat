// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const partialObservationSlotIndex = 0

func TestWorkerAnswersFetchedProbeWhenSlotFetchFails(t *testing.T) {
	fixture := newCacheFixture(t)
	worker := fixture.worker
	ctx := t.Context()
	probe := validProbe(FormatBranch(worker.Node, KindProbe, time.Now()))
	channel := worker.returnChannels[probe.Run]
	probe.ReturnEndpoint, probe.ReturnCertSHA256 = channel.endpoint, channel.certSHA256
	probe.GraphDigest = channel.binding.GraphDigest
	probeOID, err := assign(ctx, fixture.orchestrator.mailbox, &probe)
	require.NoError(t, err)
	replyCount := 0
	client := channel.client.(*fakeWorkerReturn)
	reply := client.probe
	client.probe = func(proposal ChoreographyProbeReply) (ChoreographyReceipt, error) {
		replyCount++
		require.Equal(t, channel.binding, proposal.ChoreographyRunBinding)
		require.Equal(t, worker.Node, proposal.Node)
		require.Equal(t, probe.Branch, proposal.Branch)
		require.Equal(t, probeOID, proposal.AssignmentOID)
		return reply(proposal)
	}

	slot := probe.Header
	slot.Kind = KindSlot
	slot.Branch = FormatSlotBranch(worker.Node, probe.Run, partialObservationSlotIndex)
	slotOID, err := fixture.orchestrator.mailbox.PrepareSlotNotice(ctx, &SlotNotice{Header: slot}, "")
	require.NoError(t, err)
	_, err = fixture.orchestrator.mailbox.Offer(ctx, slot.Branch, slotOID)
	require.NoError(t, err)

	reader := worker.Mailbox.(*GitMailbox)
	fetchErr := errors.New("slot fetch refused")
	transport := &mailboxInterruptedPollTransport{
		transportx: reader.remote,
		before: func(branches []string) error {
			if slices.Contains(branches, slot.Branch) {
				return fetchErr
			}
			return nil
		},
	}
	reader.remote = transport

	progress, err := worker.inspectMailbox(ctx)

	require.ErrorIs(t, err, fetchErr, "the failed slot remains visible to the caller")
	require.Equal(t, [][]string{{probe.Branch}, {slot.Branch}, {slot.Branch}}, transport.calls)
	require.Equal(t, probeOID, reader.observed[probe.Branch], "Git fetched the exact signed probe")
	require.NotContains(t, reader.observed, slot.Branch, "the failed slot can be tried again")
	require.True(t, progress, "an independently fetched probe can be answered in this poll")
	require.True(t, worker.Seen.IsSeen(probe.Run, PreflightTask, probe.Attempt))
	require.Equal(t, 1, replyCount)

	progress, err = worker.inspectMailbox(ctx)
	require.ErrorIs(t, err, fetchErr, "the slot fault continues after the probe is answered")
	require.False(t, progress)
	require.Equal(t, 1, replyCount)

	// A signed frame on a probe-named branch is still a frame. Its normal
	// ownership check must not run while the slot inventory is incomplete.
	frame := probe
	frame.Kind = KindBuild
	frame.Task = "build:package"
	frame.Branch = FormatBranch(worker.Node, KindProbe, time.Now())
	frameOID, err := assign(ctx, fixture.orchestrator.mailbox, &frame)
	require.NoError(t, err)
	stateRefusal := errors.New("stop before acting on the frame")
	ownerChecks := 0
	worker.VerifyOwner = func() error {
		ownerChecks++
		return stateRefusal
	}
	progress, err = worker.inspectMailbox(ctx)
	require.ErrorIs(t, err, fetchErr)
	require.False(t, progress)
	require.Zero(t, ownerChecks)
	require.NotContains(t, reader.observed, frame.Branch, "deferred work is reconsidered")

	transport.before = nil
	transport.calls = nil
	progress, err = worker.inspectMailbox(ctx)
	require.NoError(t, err)
	require.False(t, progress, "the ownership check stops the framed task")
	require.Equal(t, 1, replyCount, "the probe is not answered twice")
	require.Equal(t, 1, ownerChecks)
	require.ErrorIs(t, worker.refusal, stateRefusal)
	require.Equal(t, [][]string{{frame.Branch}, {slot.Branch}}, transport.calls)
	require.Equal(t, frameOID, reader.observed[frame.Branch])
	require.Equal(t, slotOID, reader.observed[slot.Branch])
}
