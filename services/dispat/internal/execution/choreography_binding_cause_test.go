// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChoreographyFatalBindingPreservesTheResolverCause(t *testing.T) {
	t.Run("stopping refusal", func(t *testing.T) {
		fixture := brokerErrorsNew(t)
		fixture.resolveErr = brokerErrorsCause

		receipt, err := fixture.broker.AcceptClaim(t.Context(), fixture.claim(t, brokerErrorsPack))

		require.True(t, receipt.Refused)
		require.Equal(t, ChoreographyRefusalStopping, receipt.RefusalReason)
		require.ErrorIs(t, err, ErrChoreographyBindingFatal)
		require.Len(t, fixture.fatal, 1)
		require.Same(t, err, fixture.fatal[0])
		require.ErrorIs(t, err, brokerErrorsCause)
	})

	t.Run("stop write failure", func(t *testing.T) {
		fixture := brokerErrorsNew(t)
		fixture.resolveErr = brokerErrorsCause
		fixture.persist.stopErr = brokerErrorsStopErr

		_, err := fixture.broker.AcceptClaim(t.Context(), fixture.claim(t, brokerErrorsPack))

		require.ErrorIs(t, err, ErrChoreographyBindingFatal)
		require.ErrorIs(t, err, brokerErrorsStopErr)
		require.ErrorIs(t, err, brokerErrorsCause)
	})
}
