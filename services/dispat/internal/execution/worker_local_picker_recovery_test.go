//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	localPickerRecoveryGate       = "signed-start-gate"
	localPickerRecoveryPlanFault  = "private source view became unreadable"
	localPickerRecoveryGraphFault = "canonical graph ref is temporarily unreadable"
	localPickerRecoveryPlanClose  = "private checkout cleanup failed"
	localPickerRecoveryOtherPlan  = "different-semantic-plan"
	localPickerRecoveryOffline    = "offline-physical-journal"
)

func TestLocalCompiledPickerOpensOnlyTheCanonicalInterpretedRun(t *testing.T) {
	ctx := t.Context()
	authority, err := OpenNodeSlotAuthority(ctx, nodeSlotsErrorsRoot(t),
		workerCompiledChannelTestNode, nodeSlotDurableWeight)
	require.NoError(t, err)
	f, persist, binding, _ := newChoreographyLedgerFixtureWithSettings(t, choreographyLedgerFixtureSettings{
		AuthorityID: authority.AuthorityID(), AdmissionSeconds: choreographyTestAdmissionSeconds,
		Mode: bootstrapInterpretationModeName, MaxAttempts: choreographyAttemptPolicyFirstAttempt,
		Tasks: []ChoreographyTaskSpec{{Task: localPickerRecoveryGate, Virtual: true}},
	})
	settings := choreographyFixtureBrokerOptions(persist)
	settings.Members[0].AuthorityID = authority.AuthorityID()
	broker, err := RecoverFirstNodeBroker(ctx, settings)
	require.NoError(t, err)
	root, bootstrap := persist.opts.GraphRootOID, persist.opts.BootstrapOID
	priorTip := remoteChoreographyOID(t, f, persist.opts.Ledger.Branch)
	w := &Worker{Node: workerCompiledChannelTestNode, Endpoint: f.endpoint, Mailbox: f.mailbox,
		Cache: f.git, ReturnSigner: f.signer, Seen: newWorkerReplayRecord(t), NodeSlots: authority, Log: zerolog.Nop(),
		Report: NodeReport{AuthorityID: authority.AuthorityID(), Capacity: nodeSlotDurableWeight,
			Limits: TransferLimits{MaxManifestBytes: choreographyFixtureDefaultPackBytes, MaxPackBytes: choreographyFixtureDefaultPackBytes}}}
	err = w.RunCompiledLocal(ctx, broker, root, root)
	require.Error(t, err, "the caller's graph root is not its signed bootstrap")
	remote := f.mailbox.remote
	readFault := errors.New(localPickerRecoveryGraphFault)
	f.mailbox.remote = &nodeSlotTaskRefFault{transportx: remote,
		pattern: nodeSlotColdHeadRefPrefix + FormatChoreographyGraphRootBranch(binding.Run), err: readFault}
	err = w.RunCompiledLocal(ctx, broker, bootstrap, root)
	require.ErrorIs(t, err, readFault)
	f.mailbox.remote = remote

	w.Report.Capacity = nodeSlotDurableFullWeight
	require.EqualError(t, w.RunCompiledLocal(ctx, broker, bootstrap, root), compiledLocalPickerIdentityError)
	w.Report.Capacity = nodeSlotDurableWeight
	require.EqualError(t, w.RunCompiledLocal(ctx, broker, bootstrap, root), interpretedRunMissingCallbackError)
	require.Empty(t, w.compiledRuns)
	require.Empty(t, w.returnChannels)

	planErr, closeErr := errors.New(localPickerRecoveryPlanFault), errors.New(localPickerRecoveryPlanClose)
	closed := 0
	w.PrepareInterpretedRun = func(_ context.Context, opts InterpretedRunOptions) (*InterpretedRun, error) {
		require.Equal(t, binding, opts.Bootstrap.ChoreographyRunBinding)
		require.Equal(t, root, opts.GraphRootOID)
		require.Equal(t, bootstrap, opts.BootstrapOID)
		return &InterpretedRun{Close: func() error { closed++; return closeErr }}, planErr
	}
	err = w.RunCompiledLocal(ctx, broker, bootstrap, root)
	require.ErrorIs(t, err, planErr)
	require.ErrorIs(t, err, closeErr)
	require.Equal(t, 1, closed)
	w.PrepareInterpretedRun = func(_ context.Context, opts InterpretedRunOptions) (*InterpretedRun, error) {
		return &InterpretedRun{Binding: opts.Bootstrap.ChoreographyRunBinding,
			Tasks: opts.Carrier.Tasks, SemanticGraphDigest: localPickerRecoveryOtherPlan,
			PrepareReady: func(context.Context, InterpretedReadyInput) (InterpretedReadyFrame, error) {
				t.Fatal("an unverified run cannot derive a ready task")
				return InterpretedReadyFrame{}, nil
			},
			Close: func() error { closed++; return nil }}, nil
	}
	require.EqualError(t, w.RunCompiledLocal(ctx, broker, bootstrap, root), interpretedRunMismatchError)
	require.Equal(t, 2, closed)
	require.Empty(t, w.compiledRuns)
	require.Empty(t, w.returnChannels)
	require.Nil(t, w.slots)

	run, stop := context.WithCancel(ctx)
	defer stop()
	w.PrepareInterpretedRun = func(_ context.Context, opts InterpretedRunOptions) (*InterpretedRun, error) {
		stop()
		return &InterpretedRun{Binding: opts.Bootstrap.ChoreographyRunBinding,
			Tasks: opts.Carrier.Tasks, SemanticGraphDigest: opts.Carrier.SemanticGraphDigest,
			PrepareReady: func(context.Context, InterpretedReadyInput) (InterpretedReadyFrame, error) {
				t.Fatal("the signed graph contains only a virtual gate")
				return InterpretedReadyFrame{}, nil
			},
			Close: func() error { closed++; return nil }}, nil
	}
	require.NoError(t, w.RunCompiledLocal(run, broker, bootstrap, root))
	require.Equal(t, 3, closed)
	require.Empty(t, w.returnChannels)
	require.NoError(t, w.WaitCompiledLocalFinality(ctx, binding.Run))
	require.Equal(t, priorTip, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
}

func TestLocalPickerFinalityDoesNotTreatAnUnreadableAuthorityAsAnEmptyRun(t *testing.T) {
	j := newHandoverJournal(t, nodeSlotDurableFullWeight)
	held := j.reserve(nodeSlotDurableFinishingTask, nodeSlotDurableWeight)
	w := &Worker{NodeSlots: j.a, Log: zerolog.Nop()}
	ctx := t.Context()
	require.EqualError(t, w.WaitCompiledLocalFinality(ctx, ""), compiledLocalPickerIdentityError)
	require.EqualError(t, w.WaitCompiledLocalFinality(ctx, held.Intent.Run), compiledLocalPickerHeldLeaseError)
	offline := filepath.Join(t.TempDir(), localPickerRecoveryOffline)
	require.NoError(t, os.Rename(j.a.dir, offline))
	require.ErrorIs(t, w.WaitCompiledLocalFinality(ctx, held.Intent.Run), os.ErrNotExist)
	require.NoError(t, os.Rename(offline, j.a.dir))
	require.EqualError(t, w.WaitCompiledLocalFinality(ctx, held.Intent.Run), compiledLocalPickerHeldLeaseError)
	j.release(held)
	require.NoError(t, w.WaitCompiledLocalFinality(ctx, held.Intent.Run))
}
