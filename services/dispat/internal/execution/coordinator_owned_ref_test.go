// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A writer who can move the Git ref but cannot sign for this run must never
// cause this run to delete that writer's tip.
func TestForeignObservedTipCannotBecomeCleanupLease(t *testing.T) {
	fixture := newCoordinatorFixture(t, TransferLimits{MaxManifestBytes: 1 << 20}, answeredPreflight)
	branch := FormatBranch("build-a", KindProbe, time.Now())
	assignment := probeAssignment("build-a", branch)
	offered, err := assign(t.Context(), fixture.orchestrator.mailbox, assignment)
	require.NoError(t, err)
	fixture.coordinator.recordOwnedRef(t.Context(), ownedRefStep{
		node: "build-a", branch: branch, oid: offered,
	})
	_, err = fixture.node.mailbox.Reread(t.Context(), branch)
	require.NoError(t, err)
	foreignSigner, err := NewSigner("another-secret")
	require.NoError(t, err)
	foreign := NewGitMailbox(fixture.node.endpoint, fixture.node.git, foreignSigner, zerolog.Nop())
	_, err = foreign.Advance(t.Context(), branch, offered, MessageResult,
		mustMarshalValue(Result{Header: replyHeader(*assignment), Assignment: offered, Status: StatusSucceeded}), nil)
	require.NoError(t, err)
	report, err := fixture.coordinator.readReport(t.Context(), fixture.coordinator.Links[0], branch, offered)
	require.NoError(t, err)
	assert.Nil(t, report, "a result nobody of this run signed is no report")
	assert.Equal(t, offered, fixture.coordinator.owned["build-a"][0].ExpectedOld)
	require.Error(t, fixture.coordinator.Close(t.Context()))
	assert.Equal(t, []string{branch}, fixture.orchestrator.remoteBranches(t))
}
