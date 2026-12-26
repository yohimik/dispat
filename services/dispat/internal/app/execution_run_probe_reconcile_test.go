// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	probeReconcileSecretEnvName     = "DISPAT_TEST_PROBE_RECONCILE_SECRET"
	probeReconcileSecretText        = "test secret for probe reconciliation"
	probeReconcilePeerName          = "probe-peer"
	probeReconcileReturnURL         = "https://127.0.0.1:43881"
	probeReconcileGenerationText    = "probe-generation"
	probeReconcilePlanID            = "probe-plan"
	probeReconcileGraphID           = "probe-graph"
	probeReconcileSnapshotMessage   = "probe snapshot"
	probeReconcileSelectionJSON     = `{"command":"release"}`
	probeReconcileOptionsJSON       = `{"strict":false}`
	probeReconcileAdmissionSeconds  = 60
	probeReconcileFirstAttemptCount = 1
	probeReconcileHookPermissions   = 0o700
	probeReconcileLockRef           = "refs/tags/" + release.LockTagName
	probeReconcileLockGuardFormat   = `#!/bin/sh
while read -r old new ref; do
  if [ "$ref" = '%s' ] && git show-ref --verify --quiet '%s'; then
    echo 'refusing to release the lock while the old probe exists' >&2
    exit 1
  fi
done
`
)

func TestInterruptedFirstRunRetiresProbeBeforeReleasingItsLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("distributed first-node journal requires durable directory replacement")
	}
	root, remote := t.TempDir(), t.TempDir()
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "commit", "--allow-empty", "-qm", "initial")
	fixtureGit(t, remote, "init", "--bare", "-q")
	endpoint := "file://" + remote
	t.Setenv(probeReconcileSecretEnvName, probeReconcileSecretText)
	settings := &config.File{Execution: &config.ExecutionConfig{
		SecretEnv: probeReconcileSecretEnvName,
		Workers:   []config.ExecutionWorkerConfig{{Name: probeReconcilePeerName, Endpoint: endpoint}},
	}}
	first := newTestApp(root, settings, zerolog.Nop())
	first.startExecutionRun()
	require.NoError(t, first.prepareFirstRunIdentity(t.Context(), probeReconcileReturnURL, ""))
	lock := release.NewLock(first.clk, release.LockSettings{
		Git: first.git, Remote: endpoint, Run: first.runID, Log: zerolog.Nop(),
		OnPrepared: func(_ context.Context, prepared release.PreparedLockIdentity) error {
			return first.returnJournal.recordPreparedLock("", prepared)
		},
	})
	require.NoError(t, lock.Acquire(t.Context()))
	probeRef := offerProbeForInterruptedFirstRun(t, first, endpoint)
	require.NoError(t, first.returnJournal.close())
	require.ElementsMatch(t, []string{probeRef, probeReconcileLockRef},
		recordGitRefsForProbeReconcile(t, remote))

	hook := fmt.Sprintf(probeReconcileLockGuardFormat, probeReconcileLockRef, probeRef)
	require.NoError(t, os.WriteFile(filepath.Join(remote, "hooks", "pre-receive"),
		[]byte(hook), probeReconcileHookPermissions))

	restarted := newTestApp(root, settings, zerolog.Nop())
	require.NoError(t, restarted.reconcilePriorFirstRun(t.Context()),
		"lock settlement must follow probe deletion")
	require.Empty(t, recordGitRefsForProbeReconcile(t, remote))
}

func offerProbeForInterruptedFirstRun(t *testing.T, first *App, endpoint string) string {
	t.Helper()
	identity, err := first.returnJournal.read()
	require.NoError(t, err)
	planned := recordGit(t, first.git.Dir, "rev-parse", "HEAD")
	plumbing := gitx.NewPlumbing(first.git)
	tree := plumbing.MakeTree(t.Context(), nil)
	snapshot := plumbing.CommitTree(t.Context(), tree, []string{planned}, probeReconcileSnapshotMessage)
	require.NoError(t, plumbing.Err())
	inputs := execution.PinnedRunInputs{
		Repositories: []execution.AssignmentRepository{{Snapshot: snapshot, PlannedHead: planned}},
		Selection:    []byte(probeReconcileSelectionJSON),
		Options:      []byte(probeReconcileOptionsJSON),
	}
	signer, err := execution.NewSigner(probeReconcileSecretText)
	require.NoError(t, err)
	mailbox := execution.NewGitMailbox(endpoint, first.git, signer, zerolog.Nop())
	limits := formatTransferLimits(first.cfg.Execution)
	bootstrap := &execution.RunBootstrap{
		Protocol: execution.ChoreographyProtocolVersion,
		ChoreographyRunBinding: execution.ChoreographyRunBinding{
			Run: identity.Run, Generation: probeReconcileGenerationText,
			PlanDigest: probeReconcilePlanID, GraphDigest: probeReconcileGraphID,
		},
		Mode: retainedRunCompilationModeName, AlgorithmVersion: execution.ChoreographyGraphAlgorithmVersion,
		JoinPolicy: execution.ChoreographyJoinPolicy{
			AdmissionDurationSeconds: probeReconcileAdmissionSeconds,
			Authorized: []execution.ChoreographyAuthorizedNode{{
				Name: probeReconcilePeerName, CoordinationEndpoint: endpoint,
			}},
		},
		CoordinationEndpoint: endpoint, ReturnEndpoint: identity.Endpoint,
		ReturnCertSHA256: identity.CertPin, PinnedInputs: inputs,
	}
	bootstrapOID, err := mailbox.PrepareChoreographyBootstrap(t.Context(), execution.ChoreographyBootstrapOptions{
		Bootstrap: bootstrap, MaxDocumentBytes: int64(limits.MaxManifestBytes), MaxTagBytes: limits.MaxPackBytes,
	})
	require.NoError(t, err)
	require.NoError(t, first.returnJournal.recordBootstrap(bootstrapOID, bootstrap.Generation))
	branch := execution.FormatBranch(probeReconcilePeerName, execution.KindProbe, time.Unix(0, 0).UTC())
	assignment := &execution.Assignment{
		Header: execution.Header{
			Protocol: bootstrap.Protocol, Kind: execution.KindProbe, Run: bootstrap.Run,
			PlanDigest: bootstrap.PlanDigest, Task: execution.PreflightTask, Attempt: probeReconcileFirstAttemptCount,
			Generation: bootstrap.Generation, Node: probeReconcilePeerName, Branch: branch,
		},
		ReturnEndpoint: bootstrap.ReturnEndpoint, ReturnCertSHA256: bootstrap.ReturnCertSHA256,
		GraphDigest: bootstrap.GraphDigest, BootstrapOID: bootstrapOID, PinnedInputs: &inputs,
	}
	probeOID, err := mailbox.PreparePinnedProbe(t.Context(), assignment, []string{snapshot, bootstrapOID})
	require.NoError(t, err)
	_, err = mailbox.Offer(t.Context(), branch, probeOID)
	require.NoError(t, err)
	return "refs/heads/" + branch
}

func recordGitRefsForProbeReconcile(t *testing.T, remote string) []string {
	t.Helper()
	return strings.Fields(recordGit(t, remote, "for-each-ref", "--format=%(refname)"))
}
