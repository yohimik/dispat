// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

type settlementUnreadPush struct {
	transportx
	ledgerBranch string
	pushes       int
	refs         []gitx.BranchAdvance
	unreadable   bool
	partialOID   string
	wrongRef     string
	mismatches   int
}

func (r *settlementUnreadPush) PushAtomicAdvances(ctx context.Context, endpoint string, refs []gitx.BranchAdvance) error {
	r.pushes++
	if err := r.transportx.PushAtomicAdvances(ctx, endpoint, refs); err != nil {
		return err
	}
	r.refs = slices.Clone(refs)
	return gitx.ErrPushUnknown
}

func (r *settlementUnreadPush) ListRemoteHeads(ctx context.Context, endpoint, pattern string) ([]gitx.RemoteHead, error) {
	if r.pushes != 0 && r.unreadable {
		return nil, errLedgerChainListingLost
	}
	if r.partialOID != "" && pattern == "refs/heads/"+r.ledgerBranch {
		return []gitx.RemoteHead{{Name: r.ledgerBranch, OID: r.partialOID}}, nil
	}
	return r.transportx.ListRemoteHeads(ctx, endpoint, pattern)
}

func (r *settlementUnreadPush) ListRemoteHeadsExact(ctx context.Context, endpoint string, branches []string) ([]gitx.RemoteHead, error) {
	if r.pushes != 0 && r.unreadable {
		return nil, errLedgerChainListingLost
	}
	heads, err := r.transportx.ListRemoteHeadsExact(ctx, endpoint, branches)
	if err != nil || r.wrongRef == "" {
		return heads, err
	}
	heads = slices.Clone(heads)
	for i := range heads {
		if heads[i].Name == r.wrongRef {
			heads[i].OID = "different-ref-tip"
			r.mismatches++
		}
	}
	return heads, nil
}

func assertSettlementReadbackRetiresPending(t *testing.T, fixture repeatedSettlementFixture, settle func() error) {
	t.Helper()
	persist := fixture.persist
	mailbox := persist.opts.Mailbox
	oldRemote := mailbox.remote
	readback := &settlementUnreadPush{transportx: oldRemote, ledgerBranch: persist.opts.Ledger.Branch, unreadable: true}
	mailbox.remote = readback
	defer func() { mailbox.remote = oldRemote }()
	var advances []ChoreographyRefAdvance
	oldCallback := persist.opts.OnRefAdvance
	persist.opts.OnRefAdvance = func(_ context.Context, advance ChoreographyRefAdvance) {
		advances = append(advances, advance)
	}
	defer func() { persist.opts.OnRefAdvance = oldCallback }()

	require.ErrorIs(t, settle(), errChoreographyAtomicUnresolved)
	pending := persist.pending
	require.NotNil(t, pending)
	readback.unreadable = false
	require.Equal(t, pending.newLedger(), remoteChoreographyOID(t, fixture.mailbox, readback.ledgerBranch))
	require.Empty(t, advances)

	if len(pending.newLedgers) > 1 {
		readback.partialOID = pending.newLedgers[0]
		assert.ErrorIs(t, settle(), errChoreographyAtomicUnresolved, "an indexed prefix is not the whole transaction")
		assert.Same(t, pending, persist.pending)
		assert.Empty(t, advances)
		readback.partialOID = ""
	}
	require.Greater(t, len(readback.refs), 1)
	readback.wrongRef = readback.refs[0].Branch
	require.NotEqual(t, readback.ledgerBranch, readback.wrongRef)
	assert.ErrorIs(t, settle(), errChoreographyAtomicUnresolved, "the ledger alone cannot prove all refs")
	assert.Positive(t, readback.mismatches, "the exact listing reported a different task tip")
	assert.Same(t, pending, persist.pending)
	assert.Empty(t, advances)

	readback.wrongRef = ""
	assert.NoError(t, settle(), "the matching signed transaction can now be adopted")
	assert.Nil(t, persist.pending, "all validated refs retire the pending write")
	assert.Equal(t, 1, readback.pushes, "recovery does not push a second time")
	require.Equal(t, pending.newLedger(), remoteChoreographyOID(t, fixture.mailbox, readback.ledgerBranch))
	require.Len(t, advances, len(readback.refs), "every exact owned ref advances once")
	for i, ref := range readback.refs {
		assert.Equal(t, ChoreographyRefAdvance{Branch: ref.Branch, OldOID: ref.ExpectedOld, NewOID: ref.OID}, advances[i])
	}
}

func TestChoreographySettlementReadbackRetiresOnlyAnExactPendingTransaction(t *testing.T) {
	t.Run("inert", func(t *testing.T) {
		fixture := repeatedSettlementInert(t, preparedBrokerPolicy{})
		assertSettlementReadbackRetiresPending(t, fixture, func() error {
			return fixture.broker.SettleInertCancellation(t.Context(), fixture.spec.Task, repeatedSettlementFailed)
		})
		_, err := fixture.persist.SealRun(t.Context(), choreographyCloseAbortedSeal)
		require.NoError(t, err)
	})
	t.Run("no claim", func(t *testing.T) {
		fixture := repeatedSettlementNoClaimPending(t, preparedBrokerPolicy{})
		assertSettlementReadbackRetiresPending(t, fixture, func() error {
			return fixture.broker.SettleNoClaimFailure(t.Context(), fixture.spec.Task, repeatedSettlementFailed)
		})
		_, err := fixture.broker.StopClaims(t.Context())
		require.NoError(t, err)
	})
	t.Run("package and frame", func(t *testing.T) {
		transaction := newSettlementTransactionFixture(t)
		transaction.stopPreparation()
		fixture := repeatedSettlementFixture{mailbox: transaction.fixture, persist: transaction.persist,
			opts: transaction.opts, broker: transaction.broker, spec: transaction.build}
		assertSettlementReadbackRetiresPending(t, fixture, func() error { return transaction.settle(t) })
		_, err := fixture.broker.StopClaims(t.Context())
		require.NoError(t, err)
	})
	t.Run("pickup", func(t *testing.T) {
		repeatedSettlementPickupHistory(t, func(fixture repeatedSettlementFixture, settle func() error) {
			assertSettlementReadbackRetiresPending(t, fixture, settle)
		})
	})
}
