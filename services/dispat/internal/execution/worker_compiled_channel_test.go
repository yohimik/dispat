// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const workerCompiledChannelTestNode = "node-a"
const workerCompiledChannelTestCapacity = 2
const workerCompiledChannelCloseError = "private interpreted plan close failed"

func newWorkerCompiledChannelTestNotice(t *testing.T, mode string) (*Worker, gitx.RemoteHead, SlotNotice) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	slots, err := OpenNodeSlotAuthority(t.Context(), root, workerCompiledChannelTestNode, workerCompiledChannelTestCapacity)
	require.NoError(t, err)
	settings := choreographyLedgerFixtureSettings{AuthorityID: slots.AuthorityID(),
		AdmissionSeconds: choreographyTestAdmissionSeconds, Mode: mode}
	if mode == bootstrapInterpretationModeName {
		settings.MaxAttempts = choreographyAttemptPolicyFirstAttempt
	}
	fixture, persist, binding, _ := newChoreographyLedgerFixtureWithSettings(t,
		settings)
	branch := FormatSlotBranch(workerCompiledChannelTestNode, binding.Run, 0)
	notice := SlotNotice{Header: Header{Protocol: ChoreographyProtocolVersion,
		Kind: KindSlot, Run: binding.Run, Generation: binding.Generation,
		PlanDigest: binding.PlanDigest, Node: workerCompiledChannelTestNode, Branch: branch},
		BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID,
		Sequence: choreographyActivatedSlotSequence}
	worker := &Worker{Node: workerCompiledChannelTestNode, Endpoint: fixture.endpoint, Mailbox: fixture.mailbox,
		NodeSlots: slots, ReturnSigner: fixture.signer, Report: NodeReport{AuthorityID: slots.AuthorityID(),
			Capacity: workerCompiledChannelTestCapacity, OS: "linux", Arch: "amd64",
			Limits: TransferLimits{MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20}}}
	return worker, gitx.RemoteHead{Name: branch}, notice
}

func TestWorkerDoesNotRememberReturnChannelBeforeSignedRosterValidation(t *testing.T) {
	worker, head, notice := newWorkerCompiledChannelTestNotice(t, bootstrapCompilationModeName)
	logs := &lockedBuffer{}
	worker.Log = zerolog.New(logs)
	_, err := worker.handleCompiledNotice(t.Context(), head, notice)
	require.NoError(t, err, "a run that admitted this node as another member is set aside, not an error")
	require.Contains(t, logs.buf.String(), compiledOtherMemberMessage)
	require.Contains(t, worker.mismatchedRuns, notice.Run, "its notice is not opened again")
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels,
		"a roster mismatch must not retain an unauthenticated return channel")
}

func TestWorkerReturnsPrivatePlannerCloseFailureBeforeInstallingRun(t *testing.T) {
	worker, head, notice := newWorkerCompiledChannelTestNotice(t, bootstrapInterpretationModeName)
	closeErr := errors.New(workerCompiledChannelCloseError)
	worker.PrepareInterpretedRun = func(context.Context, InterpretedRunOptions) (*InterpretedRun, error) {
		return &InterpretedRun{Close: func() error { return closeErr }}, nil
	}
	logs := &lockedBuffer{}
	worker.Log = zerolog.New(logs)
	_, err := worker.handleCompiledNotice(t.Context(), head, notice)
	require.ErrorIs(t, err, closeErr)
	require.Contains(t, logs.buf.String(), interpretedRunMismatchError,
		"the plan mismatch is reported once in the log; the close failure is returned")
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)
}

// TestInterpretedRunMismatchAtOpenIsNotReplannedOnEveryPoll: a node whose own
// plan of a run does not reproduce the signed graph reports it once, with the
// run and the digests, and does not materialize and plan the same pinned
// inputs again on every later poll of the same notice. Once the notice is gone
// the run is forgotten.
func TestInterpretedRunMismatchAtOpenIsNotReplannedOnEveryPoll(t *testing.T) {
	worker, head, notice := newWorkerCompiledChannelTestNotice(t, bootstrapInterpretationModeName)
	logs := &lockedBuffer{}
	worker.Log = zerolog.New(logs)
	plans := 0
	worker.PrepareInterpretedRun = func(context.Context, InterpretedRunOptions) (*InterpretedRun, error) {
		plans++
		return nil, NewInterpretedMismatch(errors.New("run derived graph digest aaaa, the signed bootstrap names bbbb"))
	}
	for range 3 {
		progress, err := worker.handleCompiledNotice(t.Context(), head, notice)
		require.NoError(t, err)
		require.False(t, progress)
	}
	require.Equal(t, 1, plans, "the immutable pinned inputs are planned once per run, not once per poll")
	reports := logs.lines(t, compiledMismatchQuarantineMessage)
	require.Len(t, reports, 1)
	require.Equal(t, notice.Run, reports[0][ChoreographyRunLogField])
	require.Contains(t, reports[0]["error"], "aaaa")
	require.Contains(t, reports[0]["error"], "bbbb")
	require.NotEmpty(t, reports[0][compiledMismatchSignedGraphLogField])
	require.Equal(t, "error", reports[0]["level"])
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.returnChannels)

	worker.forgetVanishedNotices([]string{head.Name})
	_, err := worker.handleCompiledNotice(t.Context(), head, notice)
	require.NoError(t, err)
	require.Equal(t, 2, plans, "a forgotten run is opened again if its notice reappears")
}
