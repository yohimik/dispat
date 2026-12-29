//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

type v1CoverageWire struct {
	v1Wire
	afterPrepare func(v1GitStage, []byte, error) ([]byte, error)
}

func (wire v1CoverageWire) prepareV1Git(key v1AttemptKey, stage v1GitStage, body []byte) ([]byte, error) {
	packet, err := wire.v1Wire.prepareV1Git(key, stage, body)
	return wire.afterPrepare(stage, packet, err)
}

type v1CoverageChain struct {
	v1Chain
	claimOverride     func(context.Context, v1ClaimRequest) (v1Claim, error)
	activateOverride  func(context.Context, v1Ready, [32]byte) (v1Activation, error)
	verifyOverride    func(context.Context, v1Ready, [32]byte) (v1Activation, error)
	readinessOverride func(context.Context, v1Ready) ([]byte, error)
}

func (chain v1CoverageChain) claim(ctx context.Context, request v1ClaimRequest) (v1Claim, error) {
	if chain.claimOverride != nil {
		return chain.claimOverride(ctx, request)
	}
	return chain.v1Chain.claim(ctx, request)
}

func (chain v1CoverageChain) activate(ctx context.Context, ready v1Ready, hash [32]byte) (v1Activation, error) {
	if chain.activateOverride != nil {
		return chain.activateOverride(ctx, ready, hash)
	}
	return chain.v1Chain.activate(ctx, ready, hash)
}

func (chain v1CoverageChain) verifyActivation(ctx context.Context, ready v1Ready, hash [32]byte) (v1Activation, error) {
	if chain.verifyOverride != nil {
		return chain.verifyOverride(ctx, ready, hash)
	}
	return chain.v1Chain.verifyActivation(ctx, ready, hash)
}

func (chain v1CoverageChain) signReadiness(ctx context.Context, ready v1Ready) ([]byte, error) {
	if chain.readinessOverride != nil {
		return chain.readinessOverride(ctx, ready)
	}
	return chain.v1Chain.signReadiness(ctx, ready)
}

func v1CoveragePath(t *testing.T, journal v1Journal, key any, suffix string) string {
	t.Helper()
	var path string
	require.NoError(t, journal.withFile(t.Context(), key, func(base string) error {
		path = base + suffix
		return nil
	}))
	return path
}

// A rename of an atomic file into a directory fails even for the container's owner. Preserve the prior
// bytes separately so the test can check normal recovery after the local obstruction is removed.
func blockV1Destination(t *testing.T, path string) func() {
	t.Helper()
	backup := path + ".original"
	_, err := os.Lstat(path)
	found := err == nil
	if found {
		require.NoError(t, os.Rename(path, backup))
	} else {
		require.ErrorIs(t, err, os.ErrNotExist)
	}
	require.NoError(t, os.Mkdir(path, 0700))
	return func() {
		require.NoError(t, os.Remove(path))
		if found {
			require.NoError(t, os.Rename(backup, path))
		}
	}
}

func requireV1StageMissing(t *testing.T, e v1Exchange, spec v1ExchangeSpec, stage v1GitStage, signer string) {
	t.Helper()
	_, _, err := e.wire.readV1Git(t.Context(), spec.Attempt, stage, signer)
	require.ErrorIs(t, err, errV1GitMissing)
}

func TestBondedV1ExchangeRefusesBrokenDurableEvidence(t *testing.T) {
	t.Run("corrupt-attempt-and-pinned-terms", testV1CorruptAttempt)
	t.Run("offer-packet-faults-keep-recipient", testV1OfferPacketFaults)
	t.Run("proposal-write-fails-before-send", testV1ProposalWriteFailure)
	t.Run("claim-write-fails-after-canonical-send", testV1ClaimWriteFailure)
	t.Run("approval-waits-for-durable-proof", testV1ApprovalWriteFailure)
	t.Run("missing-evidence-and-empty-readiness", testV1MissingEvidence)
	t.Run("replay-rejects-local-and-remote-substitution", testV1ProposalSubstitution)
}

func testV1CorruptAttempt(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	e := fixture.miner
	spec := fixture.spec
	e.terms = [32]byte{99}
	require.ErrorIs(t, e.propose(t.Context(), spec, fixture.inputs), errV1ExchangeMismatch)
	require.Equal(t, 0, fixture.chain.proposalSigns)
	e.terms = spec.Terms
	path := v1CoveragePath(t, e.journal, spec.Attempt, ".attempt")
	require.NoError(t, os.WriteFile(path, []byte(`{"Key":`), 0600))
	require.ErrorIs(t, e.propose(t.Context(), spec, fixture.inputs), errV1Journal)
	require.Equal(t, 0, fixture.chain.claimSends)
	requireV1StageMissing(t, e, spec, v1GitProposal, spec.MinerKey)
	require.NoError(t, os.Remove(path))
	require.NoError(t, e.propose(t.Context(), spec, fixture.inputs))
	require.Equal(t, 1, fixture.chain.claimSends)
}

func testV1OfferPacketFaults(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	e := fixture.coordinator
	job := fixture.spec.Offer.Key.Job
	work := newV1OfferedWork(job)
	work.ID = "offer-packet-faults"
	key, err := v1OfferIdentity(job, work)
	require.NoError(t, err)
	path := v1CoveragePath(t, e.journal, key, ".packet")
	require.NoError(t, os.WriteFile(path, []byte(`bad packet`), 0600))
	_, err = e.openOffer(t.Context(), job, work)
	require.ErrorIs(t, err, errV1Journal)
	require.NoError(t, os.Remove(path))
	prepared, err := e.journal.prepareOffer(t.Context(), job, work)
	require.NoError(t, err)

	e.wire = v1CoverageWire{v1Wire: fixture.coordinator.wire, afterPrepare: func(stage v1GitStage, _ []byte, err error) ([]byte, error) {
		require.Equal(t, v1GitOffer, stage)
		require.NoError(t, err)
		return nil, nil
	}}
	_, err = e.openOffer(t.Context(), job, work)
	require.ErrorIs(t, err, errV1ExchangeMismatch)
	var restore func()
	e.wire = v1CoverageWire{v1Wire: fixture.coordinator.wire, afterPrepare: func(stage v1GitStage, data []byte, err error) ([]byte, error) {
		require.Equal(t, v1GitOffer, stage)
		restore = blockV1Destination(t, path)
		return data, err
	}}
	_, err = e.openOffer(t.Context(), job, work)
	require.ErrorIs(t, err, errV1Journal)
	restore()
	_, _, err = e.wire.readV1Git(t.Context(), v1AttemptKey{Offer: key}, v1GitOffer, fixture.spec.ProjectKey)
	require.ErrorIs(t, err, errV1GitMissing)

	e.wire = fixture.coordinator.wire
	opened, err := e.openOffer(t.Context(), job, work)
	require.NoError(t, err)
	require.Equal(t, prepared, opened)
}

func testV1ProposalWriteFailure(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	e, spec := fixture.miner, fixture.spec
	invalidInputs := func(context.Context, Work) ([32]byte, error) { return [32]byte{}, errV1TestLostResponse }
	require.ErrorIs(t, e.propose(t.Context(), spec, invalidInputs), errV1Inputs)
	require.Zero(t, fixture.chain.proposalSigns)
	path := v1CoveragePath(t, e.journal, spec.Attempt, ".attempt")
	var restore func()
	e.wire = v1CoverageWire{v1Wire: e.wire, afterPrepare: func(stage v1GitStage, data []byte, err error) ([]byte, error) {
		require.Equal(t, v1GitProposal, stage)
		restore = blockV1Destination(t, path)
		return data, err
	}}
	require.ErrorIs(t, e.propose(t.Context(), spec, fixture.inputs), errV1Journal)
	restore()
	require.Zero(t, fixture.chain.claimSends)
	requireV1StageMissing(t, e, spec, v1GitProposal, spec.MinerKey)
	require.NoError(t, fixture.miner.propose(t.Context(), spec, fixture.inputs))
	require.Equal(t, 1, fixture.chain.claimSends)
}

func testV1ClaimWriteFailure(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	e, spec := fixture.miner, fixture.spec
	path := v1CoveragePath(t, e.journal, spec.Attempt, ".attempt")
	var restore func()
	e.chain = v1CoverageChain{v1Chain: fixture.chain, claimOverride: func(ctx context.Context, req v1ClaimRequest) (v1Claim, error) {
		claim, err := fixture.chain.claim(ctx, req)
		require.NoError(t, err)
		restore = blockV1Destination(t, path)
		return claim, nil
	}}
	require.ErrorIs(t, e.propose(t.Context(), spec, fixture.inputs), errV1Journal)
	restore()
	require.Equal(t, 1, fixture.chain.claimSends)
	requireV1StageMissing(t, e, spec, v1GitClaim, spec.MinerKey)
	require.NoError(t, fixture.miner.propose(t.Context(), spec, fixture.inputs))
	require.Equal(t, 1, fixture.chain.claimSends)
	proof, err := fixture.coordinator.readClaim(t.Context(), spec)
	require.NoError(t, err)
	require.Equal(t, fixture.chain.claimTx, proof.Inclusion.Tx)
}

func testV1ApprovalWriteFailure(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	c, spec := fixture.coordinator, fixture.spec
	require.NoError(t, fixture.miner.propose(t.Context(), spec, fixture.inputs))
	c.wire = v1FaultWire{v1Wire: c.wire, stage: v1GitApproval, prepareFault: errV1TestLostResponse}
	require.ErrorIs(t, c.approve(t.Context(), spec), errV1TestLostResponse)
	requireV1StageMissing(t, c, spec, v1GitApproval, spec.ProjectKey)
	path := v1CoveragePath(t, c.journal, spec.Attempt, ".attempt")
	var restore func()
	c.wire = v1CoverageWire{v1Wire: fixture.coordinator.wire, afterPrepare: func(stage v1GitStage, data []byte, err error) ([]byte, error) {
		require.Equal(t, v1GitApproval, stage)
		restore = blockV1Destination(t, path)
		return data, err
	}}
	require.ErrorIs(t, c.approve(t.Context(), spec), errV1Journal)
	restore()
	requireV1StageMissing(t, c, spec, v1GitApproval, spec.ProjectKey)
	require.NoError(t, fixture.coordinator.approve(t.Context(), spec))

	require.NoError(t, fixture.coordinator.withAttempt(t.Context(), spec, func(state *v1AttemptState, persist func() error) error {
		packet := state.Packets[v1GitApproval]
		packet.BodyHash[0] ^= 1
		state.Packets[v1GitApproval] = packet
		return persist()
	}))
	require.ErrorIs(t, fixture.coordinator.approve(t.Context(), spec), errV1ExchangeMismatch)
}

func testV1MissingEvidence(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	ctx, spec := t.Context(), fixture.spec
	c := fixture.coordinator
	c.wire = v1FaultWire{v1Wire: c.wire, stage: v1GitOffer, readFault: missingV1CoverageRecord}
	require.ErrorIs(t, c.approve(ctx, spec), errV1GitMissing)
	require.ErrorIs(t, fixture.coordinator.approve(ctx, spec), errV1GitMissing)

	fixture.chain.loseClaim = true
	require.ErrorIs(t, fixture.miner.propose(ctx, spec, fixture.inputs), errV1TestLostResponse)
	require.ErrorIs(t, fixture.coordinator.authorize(ctx, spec), errV1GitMissing)
	require.ErrorIs(t, fixture.miner.acknowledge(ctx, spec, fixture.inputs), errV1GitMissing)
	require.NoError(t, fixture.miner.propose(ctx, spec, fixture.inputs))
	require.NoError(t, fixture.coordinator.approve(ctx, spec))
	require.NoError(t, fixture.miner.acknowledge(ctx, spec, fixture.inputs))
	c = fixture.coordinator
	c.chain = v1CoverageChain{v1Chain: fixture.chain, readinessOverride: func(context.Context, v1Ready) ([]byte, error) { return nil, nil }}
	require.ErrorIs(t, c.authorize(ctx, spec), errV1ExchangeMismatch)
	requireV1StageMissing(t, c, spec, v1GitReadiness, spec.ProjectKey)
	require.Zero(t, fixture.chain.activationSends)
	require.NoError(t, fixture.coordinator.authorize(ctx, spec))
}

func missingV1CoverageRecord([]byte, []byte, error) ([]byte, []byte, error) {
	return nil, nil, errV1GitMissing
}

func testV1ProposalSubstitution(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	ctx, spec := t.Context(), fixture.spec
	require.NoError(t, fixture.miner.propose(ctx, spec, fixture.inputs))
	e := fixture.miner
	e.wire = v1FaultWire{v1Wire: e.wire, stage: v1GitProposal, readFault: missingV1CoverageRecord}
	require.ErrorIs(t, e.propose(ctx, spec, fixture.inputs), errV1GitMissing)
	e.wire = v1FaultWire{v1Wire: fixture.miner.wire, stage: v1GitProposal, readFault: func(packet, raw []byte, err error) ([]byte, []byte, error) {
		return append(packet, ' '), raw, err
	}}
	require.ErrorIs(t, e.propose(ctx, spec, fixture.inputs), errV1ExchangeMismatch)
	e.wire = fixture.miner.wire
	e.chain = v1CoverageChain{v1Chain: fixture.chain, claimOverride: func(ctx context.Context, req v1ClaimRequest) (v1Claim, error) {
		claim, err := fixture.chain.claim(ctx, req)
		claim.Request.Tx[0] ^= 1
		return claim, err
	}}
	require.ErrorIs(t, e.propose(ctx, spec, fixture.inputs), errV1ExchangeMismatch)
	proof, err := fixture.coordinator.readClaim(ctx, spec)
	require.NoError(t, err)
	require.Equal(t, fixture.chain.claimTx, proof.Inclusion.Tx)
	require.Equal(t, 1, fixture.chain.claimSends)

	require.NoError(t, fixture.miner.withAttempt(ctx, spec, func(state *v1AttemptState, persist func() error) error {
		state.Proposal.Proposal[0] ^= 1
		return persist()
	}))
	require.ErrorIs(t, fixture.miner.propose(ctx, spec, fixture.inputs), errV1ExchangeMismatch)
	require.Equal(t, 1, fixture.chain.claimSends)
}
