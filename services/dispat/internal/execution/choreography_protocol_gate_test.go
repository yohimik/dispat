// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// newProtocolGateCoordinator is a first node ready to sign a bootstrap.
func newProtocolGateCoordinator(t *testing.T, fixture *mailboxFixture, mode DistributionMode) *Coordinator {
	t.Helper()
	plumbing := gitx.NewPlumbing(fixture.git)
	tree := plumbing.MakeTree(t.Context(), nil)
	planned := plumbing.CommitTree(t.Context(), tree, nil, "planned source")
	source := plumbing.CommitTree(t.Context(), tree, []string{planned}, "captured source")
	require.NoError(t, plumbing.Err())
	coordinator := NewCoordinator("run", "plan", "generation", LocalNode{Name: "first", Capacity: 1},
		[]Link{{Name: "peer", Endpoint: fixture.endpoint}}, map[string]*GitMailbox{"peer": fixture.mailbox},
		fixture.signer, Timeouts{}, TransferLimits{MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20}, zerolog.Nop())
	coordinator.GraphDigest, coordinator.Mode = "graph", string(mode)
	coordinator.AlgorithmVersion = ChoreographyGraphAlgorithmVersion
	coordinator.CanonicalEndpoint, coordinator.canonicalMailbox = fixture.endpoint, fixture.mailbox
	coordinator.JoinPolicy = ChoreographyJoinPolicy{AdmissionDurationSeconds: 60,
		Authorized: []ChoreographyAuthorizedNode{{Name: "first", CoordinationEndpoint: fixture.endpoint},
			{Name: "peer", CoordinationEndpoint: fixture.endpoint}}}
	if mode != DistributionCompilation {
		coordinator.JoinPolicy.DistributionMode, coordinator.JoinPolicy.MaxAttempts = string(mode), 1
	}
	coordinator.ReturnEndpoint = "https://localhost:43881"
	coordinator.ReturnCertSHA256 = hex.EncodeToString(make([]byte, 32))
	coordinator.PinnedSources = &PinnedRunSources{Repositories: []AssignmentRepository{{Snapshot: source, PlannedHead: planned}}}
	coordinator.PinnedInputs = &PinnedRunInputs{Repositories: coordinator.PinnedSources.Repositories,
		Selection: []byte(`{"command":"run"}`), Options: []byte(`{"strict":false}`)}
	return coordinator
}

// TestNewRunsSignTheDependencyScopedProtocolInEveryMode: every new run signs
// bootstrap protocol 5 and every node reads it back as such, with
// dependency-scoped claim admission; interpretation keeps its pinned input
// identity under it.
func TestNewRunsSignTheDependencyScopedProtocolInEveryMode(t *testing.T) {
	for _, mode := range []DistributionMode{DistributionInterpretation, DistributionCompilation, DistributionHybrid} {
		fixture := newMailboxFixture(t)
		coordinator := newProtocolGateCoordinator(t, fixture, mode)
		require.NoError(t, coordinator.PrepareChoreographyBootstrap(t.Context(), CoordinatorBootstrapSources{}))
		retained, err := fixture.mailbox.ReadChoreographyBootstrap(t.Context(), coordinator.BootstrapOID, 1<<20, 1<<20)
		require.NoError(t, err)
		require.Equal(t, ChoreographyDependencyScopedProtocolVersion, retained.Protocol, string(mode))
		policy, err := NewDistributionPolicy(retained)
		require.NoError(t, err)
		require.Equal(t, mode == DistributionInterpretation, policy.IsInterpreted())
		require.True(t, policy.IsClaimAdmissionDependencyScoped(), string(mode))
	}
}

// TestProtocolFourBootstrapRefusedWhenModeIsNotInterpretation: protocol 4
// with any other mode is refused both when a bootstrap is written and when a
// node reads one, before any effect.
func TestProtocolFourBootstrapRefusedWhenModeIsNotInterpretation(t *testing.T) {
	fixture := newMailboxFixture(t)
	coordinator := newProtocolGateCoordinator(t, fixture, DistributionCompilation)
	_, err := fixture.mailbox.PrepareChoreographyBootstrap(t.Context(), ChoreographyBootstrapOptions{
		Bootstrap: &RunBootstrap{Protocol: ChoreographyInterpretationProtocolVersion, Mode: coordinator.Mode,
			AlgorithmVersion: ChoreographyGraphAlgorithmVersion, JoinPolicy: coordinator.JoinPolicy,
			ChoreographyRunBinding: ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"},
			CoordinationEndpoint:   fixture.endpoint, ReturnEndpoint: coordinator.ReturnEndpoint,
			ReturnCertSHA256: coordinator.ReturnCertSHA256, PinnedInputs: *coordinator.PinnedInputs},
		MaxDocumentBytes: 1 << 20, MaxTagBytes: 1 << 20})
	require.ErrorContains(t, err, bootstrapIncompleteErrorText)
	for _, mode := range []DistributionMode{DistributionCompilation, DistributionHybrid} {
		document, err := json.Marshal(RunBootstrap{Protocol: ChoreographyInterpretationProtocolVersion, Mode: string(mode)})
		require.NoError(t, err)
		oid, err := fixture.mailbox.commitMessage(t.Context(), choreographyBootstrapKind, document, nil, nil)
		require.NoError(t, err)
		_, err = fixture.mailbox.ReadChoreographyBootstrap(t.Context(), oid, 1<<20, 1<<20)
		var rejection *Rejection
		require.ErrorAs(t, err, &rejection)
		require.Equal(t, ReasonUnreadable, rejection.Reason)
	}
}

// TestUnansweredProbeOfProtocolFiveRunNamesTheProtocol: a node whose dispat
// predates protocol 5 reads the signed bootstrap as unreadable and never
// answers the probe; the first node's E225 preflight refusal names the
// protocol and the node, in every mode.
func TestUnansweredProbeOfProtocolFiveRunNamesTheProtocol(t *testing.T) {
	for _, mode := range []DistributionMode{DistributionInterpretation, DistributionCompilation, DistributionHybrid} {
		coordinator := &Coordinator{Mode: string(mode)}
		timedOut := fmt.Errorf("waiting for the node to report: %w", context.DeadlineExceeded)
		err := coordinator.explainUnansweredProbe("build-a", timedOut)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.ErrorContains(t, err, fmt.Sprintf(UnsupportedCoordinationProtocolErrorFormat,
			"build-a", ChoreographyDependencyScopedProtocolVersion))
	}
}
