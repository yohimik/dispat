// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// readbackListingCounter counts the remote listings made after each atomic
// push, until the next push.
type readbackListingCounter struct {
	transportx
	pushes   int
	readback []int
}

func (c *readbackListingCounter) PushAtomicAdvances(ctx context.Context, endpoint string,
	refs []gitx.BranchAdvance) error {
	c.pushes++
	c.readback = append(c.readback, 0)
	return c.transportx.PushAtomicAdvances(ctx, endpoint, refs)
}

func (c *readbackListingCounter) count() {
	if c.pushes > 0 {
		c.readback[c.pushes-1]++
	}
}

func (c *readbackListingCounter) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	c.count()
	return c.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (c *readbackListingCounter) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	c.count()
	return c.transportx.ListRemoteHeadsExact(ctx, remote, branches)
}

// TestChoreographyLedgerCASLandsWithoutAListingWhenThePushReportsIt: an
// accepted claim moves the task ref and the ledger in one atomic push, and a
// push that reports every ref applied is not read back: git reported the
// exact objects in place. On a hosted remote every listing is a round trip on
// the claim's critical path.
func TestChoreographyLedgerCASLandsWithoutAListingWhenThePushReportsIt(t *testing.T) {
	remote, persist, binding, spec := newChoreographyLedgerFixture(t)
	broker, err := RecoverFirstNodeBroker(t.Context(), choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: spec.Task, Attempt: choreographyGitFirstAttempt, Node: workerPickupTestNode,
		Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(),
		ProposalID: workerPickupTestProposal}
	completeChoreographyFixtureClaim(t, persist, &claim)
	counter := &readbackListingCounter{transportx: remote.mailbox.remote}
	remote.mailbox.remote = counter

	receipt, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)

	require.Equal(t, 1, counter.pushes, "the claim is one atomic push of the task ref and the ledger")
	assert.Equal(t, []int{0}, counter.readback, "an applied push is not read back")
	tip, err := remote.mailbox.readRemoteTip(t.Context(), spec.Branch)
	require.NoError(t, err)
	assert.Equal(t, receipt.OID, tip, "the claim landed where the push reported it")
}
