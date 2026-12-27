// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChoreographySettlementWakesEligibilityObserver(t *testing.T) {
	fixture := repeatedSettlementNoClaimPending(t, preparedBrokerPolicy{})
	wake := fixture.broker.EligibilityWake()
	require.NotNil(t, wake)
	select {
	case <-wake:
		t.Fatal("the eligibility observer was already awake")
	default:
	}

	require.NoError(t, fixture.broker.SettleNoClaimFailure(t.Context(), fixture.spec.Task, repeatedSettlementFailed))
	select {
	case <-wake:
	default:
		t.Fatal("the ordinary signed settlement left the eligibility observer waiting")
	}
}
