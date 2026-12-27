//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	workerStorageRecoveryReport    = "report-1"
	workerStorageRecoveryBlocker   = "the staging location is occupied"
	workerStorageRecoveryClaim     = "local-claim"
	workerStorageRecoveryTask      = "core:build"
	workerStorageRecoveryPackBytes = 1 << 20
)

type workerStorageStopMailbox struct {
	*fakeMailbox
	cancel context.CancelFunc
}

func (m *workerStorageStopMailbox) Observe(ctx context.Context, pattern string,
	wanted func(string) bool) ([]gitx.RemoteHead, error) {
	m.cancel()
	return m.fakeMailbox.Observe(ctx, pattern, wanted)
}

func TestWorkerPreservesCheckoutWhenPhysicalAuthorityCannotBeRead(t *testing.T) {
	authority, err := OpenNodeSlotAuthority(t.Context(), nodeSlotsErrorsRoot(t),
		workerRestartTaskDirNode, workerRestartTaskDirCapacity)
	require.NoError(t, err)
	w, mailbox := newWorkerFixture(t, "", ChainTip{}, nil)
	mailbox.heads = nil
	w.NodeSlots = authority
	w.Report.Capacity = workerRestartTaskDirCapacity
	var logs bytes.Buffer
	w.Log = zerolog.New(&logs)
	marker := filepath.Join(w.StateDir, taskWorkDir, workerRestartTaskDirRun, workerRestartTaskDirMarker)
	require.NoError(t, os.MkdirAll(filepath.Dir(marker), workerRestartTaskDirMode))
	require.NoError(t, os.WriteFile(marker, []byte(workerRestartTaskDirMarkerText), workerRestartTaskDirFileMode))
	offline := filepath.Join(t.TempDir(), localPickerRecoveryOffline)
	require.NoError(t, os.Rename(authority.dir, offline))
	run, stop := context.WithCancel(t.Context())
	defer stop()
	w.Mailbox = &workerStorageStopMailbox{fakeMailbox: mailbox, cancel: stop}
	w.Serve(run)
	require.ErrorIs(t, w.Err(), os.ErrNotExist)
	require.Contains(t, logs.String(), workerRuntimeRecoverSlotsMessage)
	content, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, workerRestartTaskDirMarkerText, string(content))

	require.NoError(t, os.Rename(offline, authority.dir))
	next, cleanMailbox := newWorkerFixture(t, "", ChainTip{}, nil)
	cleanMailbox.heads = nil
	next.NodeSlots, next.StateDir, next.Report = authority, w.StateDir, w.Report
	restarted, done := context.WithCancel(t.Context())
	defer done()
	next.Mailbox = &workerStorageStopMailbox{fakeMailbox: cleanMailbox, cancel: done}
	next.Serve(restarted)
	require.NoError(t, next.Err())
	require.NoFileExists(t, marker, "clean startup removes the checkout only after auditing an empty authority")
}

func TestWorkerResultPackStaysUnsubmittedUntilStagingAndClaimIdentityAreUsable(t *testing.T) {
	f := newMailboxFixture(t)
	binding := testReturnBinding()
	branch := FormatChoreographyTaskBranch(binding.Run, workerStorageRecoveryTask)
	assignment := Assignment{Header: Header{Protocol: ProtocolVersion, Kind: KindBuild,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Node: nodeSlotColdNode, Task: workerStorageRecoveryTask, Attempt: nodeSlotMinimumAttemptCount, Branch: branch},
		Limits: TransferLimits{MaxPackBytes: workerStorageRecoveryPackBytes}}
	task := &claimedTask{assignment: assignment, tip: ChainTip{Branch: branch, OID: nodeSlotsErrorsEvidenceOID},
		claimed: workerStorageRecoveryClaim}
	report := Result{Header: assignment.Header, Status: StatusSucceeded}
	calls := 0
	client := &fakeWorkerReturn{result: func(p ChoreographyResultProposal, payload io.ReadSeeker) (ChoreographyReceipt, error) {
		calls++
		require.Equal(t, workerStorageRecoveryClaim, p.ClaimOID)
		require.Equal(t, branch, p.Branch)
		data, err := io.ReadAll(payload)
		require.NoError(t, err)
		require.Equal(t, p.PayloadBytes, int64(len(data)))
		require.NotEmpty(t, data)
		query, err := FormatResultReceiptQuery(p)
		require.NoError(t, err)
		return testReturnReceipt(choreographyResultKind, binding, p.Task, p.Attempt, p.Node,
			p.Branch, p.ProposalID, query.ProposalDigest, workerStorageRecoveryReport), nil
	}}
	state := filepath.Join(t.TempDir(), "pack-staging")
	w := &Worker{Node: assignment.Node, ReturnSigner: f.signer, StateDir: state, Log: zerolog.Nop(),
		Report: NodeReport{Limits: assignment.Limits}, returnChannels: map[string]*workerReturnChannel{
			assignment.Run: {binding: binding, client: client},
		}}
	ctx := t.Context()
	oid, err := w.returnTaskResult(ctx, task, report, nil)
	require.EqualError(t, err, workerReturnPackUnavailableError)
	require.Empty(t, oid)
	require.Zero(t, calls)

	w.Cache = f.git
	require.NoError(t, os.WriteFile(state, []byte(workerStorageRecoveryBlocker), nodeSlotPrivateFileMode))
	oid, err = w.returnTaskResult(ctx, task, report, nil)
	require.ErrorContains(t, err, "opening bounded result pack")
	require.Empty(t, oid)
	require.Zero(t, calls)
	bytes, err := os.ReadFile(state)
	require.NoError(t, err)
	require.Equal(t, workerStorageRecoveryBlocker, string(bytes))
	require.NoError(t, os.Remove(state))
	require.NoError(t, os.Mkdir(state, nodeSlotPrivateDirectoryMode))

	task.claimed = ""
	oid, err = w.returnTaskResult(ctx, task, report, nil)
	require.Error(t, err)
	require.Empty(t, oid)
	require.Zero(t, calls)
	task.claimed = workerStorageRecoveryClaim
	oid, err = w.returnTaskResult(ctx, task, report, nil)
	require.NoError(t, err)
	require.Equal(t, workerStorageRecoveryReport, oid)
	require.Equal(t, 1, calls)
	staged, err := os.ReadDir(state)
	require.NoError(t, err)
	require.Empty(t, staged)
	require.Empty(t, f.remoteBranches(t))
}
