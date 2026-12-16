// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const futureDistributionMode = "speculation"

// A bootstrap signed in a mode this binary does not implement is refused as
// that, naming the mode, rather than as an unreadable message.
func TestBootstrapInAnUnimplementedModeIsRefusedNamingTheMode(t *testing.T) {
	fixture := newMailboxFixture(t)
	document, err := json.Marshal(RunBootstrap{Protocol: ChoreographyProtocolVersion, Mode: futureDistributionMode})
	require.NoError(t, err)
	oid, err := fixture.mailbox.commitMessage(t.Context(), choreographyBootstrapKind, document, nil, nil)
	require.NoError(t, err)
	_, err = fixture.mailbox.ReadChoreographyBootstrap(t.Context(), oid, 1<<20, 1<<20)
	var rejection *Rejection
	require.ErrorAs(t, err, &rejection)
	require.Equal(t, ReasonDistributionMode, rejection.Reason)
	require.Equal(t, futureDistributionMode, rejection.Mode)
}

// The choreographer reports the refusal once, with its name, its version and
// the mode, and the caller treats the run as refused rather than as a failed
// poll.
func TestChoreographerReportsAnUnimplementedModeWithItsVersion(t *testing.T) {
	worker, _ := newWorkerFixture(t, "unused", ChainTip{}, validProbe("unused"))
	var logs bytes.Buffer
	worker.Log = zerolog.New(&logs)
	worker.Report.Dispat = "1.11.0-rc.12"
	refused := fmt.Errorf("authenticating retained run bootstrap: %w",
		&Rejection{Reason: ReasonDistributionMode, Mode: futureDistributionMode})
	require.True(t, worker.refuseUnsupportedMode(refused))
	require.Contains(t, logs.String(), fmt.Sprintf(UnsupportedDistributionModeErrorFormat,
		worker.Node, "1.11.0-rc.12", futureDistributionMode))
	require.Contains(t, logs.String(), `"level":"error"`)
	require.Contains(t, logs.String(), CodeConfiguration)
	require.False(t, worker.refuseUnsupportedMode(&Rejection{Reason: ReasonChain}))
	require.False(t, worker.refuseUnsupportedMode(errors.New("transport failed")))
}

// The first node's preflight refusal for a node that never answered names the
// run's protocol and mode: every mode signs protocol 5, so a node that does
// not implement either refuses the probe and never answers.
func TestUnansweredProbeNamesTheRunMode(t *testing.T) {
	coordinator := &Coordinator{Mode: bootstrapHybridModeName}
	timedOut := fmt.Errorf("waiting for the node to report: %w", context.DeadlineExceeded)
	err := coordinator.explainUnansweredProbe("build-a", timedOut)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorContains(t, err, fmt.Sprintf(UnsupportedCoordinationProtocolErrorFormat,
		"build-a", ChoreographyDependencyScopedProtocolVersion))
	require.ErrorContains(t, err, "does not implement distribution mode "+bootstrapHybridModeName)
	other := errors.New("platform mismatch")
	require.Equal(t, other, coordinator.explainUnansweredProbe("build-a", other))
}
