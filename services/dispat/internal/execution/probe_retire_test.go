// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	probeRetireTestRun       = "run-1"
	probeRetireTestBootstrap = "0123456789abcdef0123456789abcdef01234567"
)

// offerRetireProbe offers a probe of run with bootstrap on mailbox and
// answers its branch.
func offerRetireProbe(t *testing.T, mailbox *GitMailbox, run, bootstrap string) string {
	t.Helper()
	branch := FormatBranch("build-a", KindProbe, time.Now())
	assignment := probeAssignment("build-a", branch)
	assignment.Run, assignment.BootstrapOID = run, bootstrap
	_, err := assign(t.Context(), mailbox, assignment)
	require.NoError(t, err)
	return branch
}

// A run that is over left probes: the next run deletes those whose signed
// assignment names that run and bootstrap, answered or not, and leaves
// another run's probe, a probe signed with another secret and any other
// branch.
func TestRetireOverRunProbesDeletesOnlyThatRunsAuthenticProbes(t *testing.T) {
	f := newMailboxFixture(t)
	unanswered := offerRetireProbe(t, f.mailbox, probeRetireTestRun, probeRetireTestBootstrap)
	answered := offerRetireProbe(t, f.mailbox, probeRetireTestRun, probeRetireTestBootstrap)
	offered := f.remoteTip(t, answered)
	claim, err := f.mailbox.Advance(t.Context(), answered, offered, MessageClaim, []byte(`{}`), nil)
	require.NoError(t, err)
	_, err = f.mailbox.Advance(t.Context(), answered, claim, MessageResult, []byte(`{}`), nil)
	require.NoError(t, err)
	otherRun := offerRetireProbe(t, f.mailbox, "run-2", probeRetireTestBootstrap)
	otherBootstrap := offerRetireProbe(t, f.mailbox, probeRetireTestRun, "fedcba9876543210fedcba9876543210fedcba98")
	otherSigner, err := NewSigner("another secret")
	require.NoError(t, err)
	foreign := offerRetireProbe(t, NewGitMailbox(f.endpoint, f.git, otherSigner, zerolog.Nop()),
		probeRetireTestRun, probeRetireTestBootstrap)
	task := FormatBranch("build-a", KindBuild, time.Now())
	_, err = assign(t.Context(), f.mailbox, probeAssignment("build-a", task))
	require.NoError(t, err)

	reader := f.second(t)
	retired, err := RetireOverRunProbes(t.Context(), OverRunProbes{Mailbox: reader.mailbox,
		Run: probeRetireTestRun, BootstrapOID: probeRetireTestBootstrap, Nodes: []string{"build-a"},
		MaxDocumentBytes: 1 << 20})

	require.NoError(t, err)
	require.ElementsMatch(t, []string{unanswered, answered}, retired.Deleted)
	require.Empty(t, retired.Retained)
	require.ElementsMatch(t, []string{otherRun, otherBootstrap, foreign, task}, f.remoteBranches(t))
}

// A run that is over is named by its run and bootstrap; without them nothing
// is read.
func TestRetireOverRunProbesNeedsTheRunAndItsBootstrap(t *testing.T) {
	f := newMailboxFixture(t)
	offerRetireProbe(t, f.mailbox, probeRetireTestRun, probeRetireTestBootstrap)

	_, err := RetireOverRunProbes(t.Context(), OverRunProbes{Mailbox: f.mailbox, Run: probeRetireTestRun,
		MaxDocumentBytes: 1 << 20})

	require.ErrorContains(t, err, "needs its run and bootstrap")
	require.Len(t, f.remoteBranches(t), 1)
}

// A node that never answers while its mailbox holds another run's
// unanswered probe for it is refused with the usual explanation and, beside
// it, that probe named and what to do.
func TestUnansweredProbeBesideAnotherRunsProbeNamesIt(t *testing.T) {
	fixture := newCoordinatorFixture(t, TransferLimits{MaxManifestBytes: 1 << 20}, silentPreflight)
	fixture.coordinator.Mode = bootstrapCompilationModeName
	leftover := offerRetireProbe(t, fixture.orchestrator.mailbox, "run-0", probeRetireTestBootstrap)

	err := fixture.coordinator.Preflight(t.Context(), nil)

	require.Error(t, err)
	require.ErrorContains(t, err, leftover)
	require.ErrorContains(t, err, "unanswered probe branches of another run for this node")
	require.ErrorContains(t, err, "delete them")
	require.ErrorContains(t, err, "does not implement", "the usual explanation is kept")
	require.NoError(t, fixture.coordinator.Close(t.Context()))
	require.Equal(t, []string{leftover}, fixture.orchestrator.remoteBranches(t), "the leftover is only named")
	requireNoTransportRefs(t, fixture.coordinator.mailboxes["build-a"].plumbing)
}

// The refusal names no probe the node would not answer before this run's:
// one of a node whose name extends this node's, and one another run's node
// already answered. It keeps the usual explanation alone.
func TestUnansweredProbeNamesNoOtherNodesOrAnsweredProbe(t *testing.T) {
	fixture := newCoordinatorFixture(t, TransferLimits{MaxManifestBytes: 1 << 20}, silentPreflight)
	fixture.coordinator.Mode = bootstrapCompilationModeName
	mailbox := fixture.orchestrator.mailbox
	longer := FormatBranch("build-a-2", KindProbe, time.Now())
	assignment := probeAssignment("build-a-2", longer)
	assignment.Run, assignment.BootstrapOID = "run-0", probeRetireTestBootstrap
	_, err := assign(t.Context(), mailbox, assignment)
	require.NoError(t, err)
	answered := offerRetireProbe(t, mailbox, "run-0", probeRetireTestBootstrap)
	claim, err := mailbox.Advance(t.Context(), answered, fixture.orchestrator.remoteTip(t, answered),
		MessageClaim, []byte(`{}`), nil)
	require.NoError(t, err)
	_, err = mailbox.Advance(t.Context(), answered, claim, MessageResult, []byte(`{}`), nil)
	require.NoError(t, err)

	err = fixture.coordinator.Preflight(t.Context(), nil)

	require.Error(t, err)
	require.NotContains(t, err.Error(), longer, "another node's probe is not this node's")
	require.NotContains(t, err.Error(), answered, "an answered probe keeps no node from this run's")
	require.NotContains(t, err.Error(), "probe branches of another run")
	require.ErrorContains(t, err, "does not implement")
	require.NoError(t, fixture.coordinator.Close(t.Context()))
}

// More than one transport batch of another run's probes for the same node
// sorts before the probe of the run that is over: every batch is read, the
// run's probe is deleted, and no fetched ref is left in the local store.
func TestRetireOverRunProbesReadsEveryBatch(t *testing.T) {
	f := newMailboxFixture(t)
	for range gitx.MaxTransportBatch + 1 {
		branch := FormatBranchPrefix("build-a") + "20200101-" + KindProbe + "-" + formatRandomHex(16)
		assignment := probeAssignment("build-a", branch)
		assignment.Run, assignment.BootstrapOID = "run-2", probeRetireTestBootstrap
		_, err := assign(t.Context(), f.mailbox, assignment)
		require.NoError(t, err)
	}
	own := offerRetireProbe(t, f.mailbox, probeRetireTestRun, probeRetireTestBootstrap)
	reader := f.second(t)

	retired, err := RetireOverRunProbes(t.Context(), OverRunProbes{Mailbox: reader.mailbox,
		Run: probeRetireTestRun, BootstrapOID: probeRetireTestBootstrap, Nodes: []string{"build-a"},
		MaxDocumentBytes: 1 << 20})

	require.NoError(t, err)
	require.Equal(t, []string{own}, retired.Deleted)
	require.NotContains(t, f.remoteBranches(t), own)
	require.Len(t, f.remoteBranches(t), gitx.MaxTransportBatch+1, "another run's probes are left")
	requireNoTransportRefs(t, reader.git)
}

// A probe branch of a node the run did not name is never fetched, and a
// fetch that fails leaves no transport ref behind.
func TestRetireOverRunProbesFetchesOnlyItsNodesProbes(t *testing.T) {
	f := newMailboxFixture(t)
	other := FormatBranch("build-b", KindProbe, time.Now())
	assignment := probeAssignment("build-b", other)
	assignment.Run, assignment.BootstrapOID = probeRetireTestRun, probeRetireTestBootstrap
	_, err := assign(t.Context(), f.mailbox, assignment)
	require.NoError(t, err)
	offerRetireProbe(t, f.mailbox, probeRetireTestRun, probeRetireTestBootstrap)
	reader := f.second(t)
	recorder := &fetchFault{transportx: reader.mailbox.remote}
	reader.mailbox.remote = recorder

	retired, err := RetireOverRunProbes(t.Context(), OverRunProbes{Mailbox: reader.mailbox,
		Run: probeRetireTestRun, BootstrapOID: probeRetireTestBootstrap, Nodes: []string{"build-a"},
		MaxDocumentBytes: 1 << 20})

	require.Error(t, err, "the fetch failed")
	require.Empty(t, retired.Deleted)
	require.NotContains(t, recorder.fetched, other, "build-b is not a node of the run")
	require.Len(t, f.remoteBranches(t), 2)
	requireNoTransportRefs(t, reader.git)
}

// fetchFault fetches, then answers the fetch with an error, as a fetch that
// wrote some refs before it failed.
type fetchFault struct {
	transportx
	fetched []string
}

func (f *fetchFault) FetchRefs(ctx context.Context, remote string, branches []string) error {
	f.fetched = append(f.fetched, branches...)
	if err := f.transportx.FetchRefs(ctx, remote, branches); err != nil {
		return err
	}
	return errors.New("fetch interrupted")
}

// requireNoTransportRefs fails where the local store still holds a ref a
// mailbox fetched.
func requireNoTransportRefs(t *testing.T, git *gitx.LocalGitx) {
	t.Helper()
	out, err := exec.Command("git", "-C", git.Dir, "for-each-ref", "--format=%(refname)",
		gitx.TransportRefPrefix).CombinedOutput()
	require.NoError(t, err, "%s", out)
	require.Empty(t, strings.TrimSpace(string(out)), "no fetched ref is left")
}

// remoteTip is the mailbox's current tip of branch.
func (f *mailboxFixture) remoteTip(t *testing.T, branch string) string {
	t.Helper()
	heads, err := f.mailbox.remote.ListRemoteHeads(t.Context(), f.endpoint, "refs/heads/"+branch)
	require.NoError(t, err)
	require.Len(t, heads, 1)
	return heads[0].OID
}
