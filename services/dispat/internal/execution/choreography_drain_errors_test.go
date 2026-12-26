// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	drainErrorsSeedByte = 9
	drainErrorsRequest  = "drain-request"
	drainErrorsOther    = "other"
)

func drainErrorsKey() ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{drainErrorsSeedByte}, ed25519.SeedSize))
}

func drainErrorsPolicy(lateJoin bool) ChoreographyJoinPolicy {
	public, _ := drainErrorsKey().Public().(ed25519.PublicKey)
	return ChoreographyJoinPolicy{Authorized: []ChoreographyAuthorizedNode{{Name: brokerErrorsWorker,
		IdentityPublicKey: base64.RawURLEncoding.EncodeToString(public), LateJoin: lateJoin}}}
}

func drainErrorsProposal() ChoreographyDrainProposal {
	return ChoreographyDrainProposal{ChoreographyRunBinding: brokerErrorsBinding(), BootstrapOID: brokerErrorsBootstrap,
		GraphRootOID: brokerErrorsRoot, Node: brokerErrorsWorker, CapacityAuthorityID: brokerErrorsWorkerAuth,
		MembershipEpochOID: brokerErrorsEpoch, ExpectedLedgerOID: brokerErrorsHead, RequestID: drainErrorsRequest}
}

func drainErrorsSigned(t *testing.T, edit func(*ChoreographyDrainProposal)) ChoreographyDrainProposal {
	t.Helper()
	p := drainErrorsProposal()
	if edit != nil {
		edit(&p)
	}
	require.NoError(t, SignChoreographyDrainProposal(&p, drainErrorsKey()))
	return p
}

func TestDrainErrorsIdentityChecks(t *testing.T) {
	signed := drainErrorsSigned(t, nil)
	require.NoError(t, VerifyChoreographyDrainIdentity(drainErrorsPolicy(true), signed))
	require.NoError(t, VerifyChoreographyDrainIdentity(drainErrorsPolicy(false), drainErrorsProposal()),
		"a member admitted before the run signs no drain")
	require.EqualError(t, VerifyChoreographyDrainIdentity(ChoreographyJoinPolicy{}, signed), choreographyDrainIdentityError)
	unsigned := drainErrorsProposal()
	require.EqualError(t, VerifyChoreographyDrainIdentity(drainErrorsPolicy(true), unsigned), choreographyDrainIdentityError)
	moved := signed
	moved.RequestID = drainErrorsOther
	require.EqualError(t, VerifyChoreographyDrainIdentity(drainErrorsPolicy(true), moved), choreographyDrainIdentityError)
	require.EqualError(t, SignChoreographyDrainProposal(nil, drainErrorsKey()), choreographyDrainIdentityError)
	short := drainErrorsProposal()
	require.EqualError(t, SignChoreographyDrainProposal(&short, drainErrorsKey()[:ed25519.SeedSize]), choreographyDrainIdentityError)
	require.Empty(t, short.IdentitySignature)
	_, err := FormatChoreographyDrainReceiptQuery(ChoreographyDrainProposal{})
	require.EqualError(t, err, choreographyDrainInvalidError)
}

func TestDrainErrorsLookupNeedsTheDrainStore(t *testing.T) {
	fx := brokerErrorsNew(t)
	query := ChoreographyDrainReceiptQuery{ChoreographyRunBinding: brokerErrorsBinding(), GraphRootOID: brokerErrorsRoot}
	_, found, err := fx.broker.LookupDrainReceipt(t.Context(), query)
	require.False(t, found)
	require.EqualError(t, err, choreographyDrainInvalidError)
	persist := fx.settling()
	persist.lookupErr = brokerErrorsCause
	_, _, err = fx.broker.LookupDrainReceipt(t.Context(), query)
	require.ErrorIs(t, err, brokerErrorsCause)
	query.GraphRootOID = drainErrorsOther
	_, _, err = fx.broker.LookupDrainReceipt(t.Context(), query)
	require.EqualError(t, err, choreographyDrainInvalidError)
}

func TestDrainErrorsDrainRefusedAtEachStep(t *testing.T) {
	rows := []struct {
		name     string
		plain    bool
		policy   *ChoreographyJoinPolicy
		setup    func(*brokerErrorsFixture, *brokerErrorsSettlePersist)
		edit     func(*ChoreographyDrainProposal)
		want     string
		cause    error
		reason   string
		draining bool
	}{
		{name: "incomplete proposal", edit: func(p *ChoreographyDrainProposal) { p.RequestID = "" }, want: choreographyDrainInvalidError},
		{name: "another graph root", edit: func(p *ChoreographyDrainProposal) { p.GraphRootOID = drainErrorsOther }, want: choreographyDrainInvalidError},
		{name: "node outside the policy", policy: &ChoreographyJoinPolicy{}, want: choreographyDrainIdentityError},
		{name: "no drain store", plain: true, want: choreographyDrainInvalidError},
		{name: "receipt lookup fails",
			setup: func(_ *brokerErrorsFixture, p *brokerErrorsSettlePersist) { p.lookupErr = brokerErrorsCause }, cause: brokerErrorsCause},
		{name: "stale membership epoch", edit: func(p *ChoreographyDrainProposal) { p.MembershipEpochOID = drainErrorsOther },
			want: choreographyDrainInvalidError},
		{name: "stopping and head unreadable",
			setup: func(fx *brokerErrorsFixture, p *brokerErrorsSettlePersist) {
				fx.broker.stopping, p.headErr = true, brokerErrorsCause
			}, cause: brokerErrorsCause},
		{name: "already draining", setup: func(fx *brokerErrorsFixture, _ *brokerErrorsSettlePersist) {
			fx.broker.draining[brokerErrorsWorker] = true
		}, reason: choreographyDrainRefusalAlready, draining: true},
		{name: "drain not written",
			setup: func(_ *brokerErrorsFixture, p *brokerErrorsSettlePersist) { p.settleErr = brokerErrorsCause }, cause: brokerErrorsCause},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			fx.broker.joinPolicy = drainErrorsPolicy(true)
			if row.policy != nil {
				fx.broker.joinPolicy = *row.policy
			}
			var persist *brokerErrorsSettlePersist
			if !row.plain {
				persist = fx.settling()
			}
			if row.setup != nil {
				row.setup(fx, persist)
			}
			receipt, err := fx.broker.DrainNode(t.Context(), drainErrorsSigned(t, row.edit))
			switch {
			case row.reason != "":
				require.NoError(t, err)
				require.True(t, receipt.Refused)
				require.Equal(t, row.reason, receipt.Reason)
			case row.cause != nil:
				require.ErrorIs(t, err, row.cause)
			default:
				require.EqualError(t, err, row.want)
			}
			require.Equal(t, row.draining, fx.broker.draining[brokerErrorsWorker])
			require.Equal(t, brokerErrorsEpoch, fx.broker.memberEpoch[brokerErrorsWorker], "a refused drain keeps the member's epoch")
		})
	}
}
