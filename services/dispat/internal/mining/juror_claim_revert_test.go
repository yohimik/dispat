//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestJurorStopsOnlyWhenAllFailedClaimsDefinitelyReverted(t *testing.T) {
	for _, tc := range []struct {
		name            string
		lastError       error
		expectedTickets []uint64
	}{
		{
			name: "both execution reverts", lastError: marketapi.ErrContractReverted,
			expectedTickets: []uint64{7, 9},
		},
		{
			name: "one execution revert and one generic refusal", lastError: marketapi.ErrRejectedEstimate,
			expectedTickets: []uint64{7, 9, 7, 9},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			juror, runtime := newJurorClaimRetry()
			runtime.failures = []error{fmt.Errorf("fixture failed receipt: %w", marketapi.ErrContractReverted), tc.lastError}
			checkJurorClaimTick(t, juror)
			require.Zero(t, juror.work.backlog())
			checkJurorClaimTick(t, juror)
			require.Equal(t, tc.expectedTickets, runtime.attempts)
		})
	}
}
