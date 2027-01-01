//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBondedV1PrecommitAcceptsZeroCommitmentAllowance(t *testing.T) {
	fixture := newV1PrecommitTestFixture(t)
	ctx := t.Context()
	// Seed the recorded activation as it would be for authenticated zero terms.
	// Keep the activation tick and the inclusive execution tick unchanged.
	require.NoError(t, fixture.miner.withAttempt(ctx, fixture.spec, func(state *v1AttemptState, persist func() error) error {
		activation := &state.Command.Activation
		activation.Deadline -= activation.CommitmentSeconds
		activation.ExecutionSeconds -= activation.CommitmentSeconds
		activation.CommitmentSeconds = 0
		fixture.adapter.quote.Deadline = activation.Deadline
		return persist()
	}))

	require.NoError(t, fixture.client.commit(ctx, fixture.spec))
	record := fixture.readRecord(t)
	require.Zero(t, record.Request.Margin)
	require.Equal(t, fixture.adapter.commitProof.Inclusion, record.Commit)
	require.Equal(t, 1, fixture.adapter.commitSends)

	restarted := v1Precommit{exchange: fixture.miner, chain: &fixture.adapter}
	require.NoError(t, restarted.commit(ctx, fixture.spec))
	require.Equal(t, record, fixture.readRecord(t))
	require.Equal(t, 1, fixture.adapter.commitSends)
}
