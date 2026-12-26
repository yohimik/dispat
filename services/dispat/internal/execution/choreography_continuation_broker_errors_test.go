// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const continuationErrorsBadPickup = "zz"

func continuationErrorsProposal(t *testing.T, fx *brokerErrorsFixture) ChoreographyClaimProposal {
	t.Helper()
	p := fx.claim(t, brokerErrorsBuild)
	p.Continuation, p.InputsDigest = true, ""
	brokerErrorsSealClaim(t, &p)
	return p
}

func TestContinuationBrokerErrorsDeclinedContinuation(t *testing.T) {
	rows := []struct {
		name      string
		setup     func(*brokerErrorsFixture)
		edit      func(*testing.T, *ChoreographyClaimProposal)
		undecided bool
		unsettled bool
		refused   bool
	}{
		{name: "finished task continuation is refused durably", refused: true},
		{name: "unwritten refusal leaves the answer unsettled",
			setup: func(fx *brokerErrorsFixture) { fx.persist.refusalErr = brokerErrorsCause }, unsettled: true},
		{name: "malformed pickup binds nothing",
			edit: brokerErrorsResealed(func(p *ChoreographyClaimProposal) { p.PickupID = continuationErrorsBadPickup }), undecided: true},
		{name: "another graph root binds nothing",
			edit: func(_ *testing.T, p *ChoreographyClaimProposal) { p.GraphRootOID = brokerErrorsOtherOID }, undecided: true},
		{name: "unreadable late join key binds nothing",
			setup: func(fx *brokerErrorsFixture) {
				fx.broker.joinPolicy.Authorized = []ChoreographyAuthorizedNode{{Name: brokerErrorsWorker, LateJoin: true, IdentityPublicKey: brokerErrorsBadKey}}
			}, undecided: true},
		{name: "lease of another attempt binds nothing",
			edit: func(_ *testing.T, p *ChoreographyClaimProposal) { p.LeaseIntentID = brokerErrorsOtherOID }, undecided: true},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fx := brokerErrorsNew(t)
			fx.claimed(brokerErrorsBuild)
			if row.setup != nil {
				row.setup(fx)
			}
			continuation := continuationErrorsProposal(t, fx)
			if row.edit != nil {
				row.edit(t, &continuation)
			}
			receipt, answer, err := fx.broker.AcceptResultWithContinuation(t.Context(), fx.result(t, brokerErrorsBuild),
				brokerErrorsPayload(t), continuation)
			require.NoError(t, err)
			require.True(t, receipt.Accepted, "a declined continuation never costs the Result")
			require.Equal(t, brokerErrorsResultOID, fx.task(brokerErrorsBuild).result)
			require.Equal(t, row.undecided, answer.IsUndecided)
			require.Equal(t, row.unsettled, answer.IsUnsettled)
			require.Equal(t, row.refused, answer.Receipt.Refused)
			if row.refused {
				require.Equal(t, []string{ChoreographyRefusalTerminal}, fx.persist.refusals)
			} else {
				require.Empty(t, fx.persist.refusals)
			}
		})
	}
}

func TestContinuationBrokerErrorsResultFailureIsReturned(t *testing.T) {
	fx := brokerErrorsNew(t)
	continuation := continuationErrorsProposal(t, fx)
	receipt, answer, err := fx.broker.AcceptResultWithContinuation(t.Context(), fx.result(t, brokerErrorsBuild),
		brokerErrorsPayload(t), continuation)
	require.EqualError(t, err, choreographyBrokerResultDoesNotAnswerTheActiveClaimError)
	require.Equal(t, ChoreographyReceipt{}, receipt)
	require.Equal(t, ChoreographyContinuationAnswer{}, answer)
	require.Empty(t, fx.persist.refusals)
}
