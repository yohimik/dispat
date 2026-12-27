//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNodeSlotsHeldWithholdsLeasesOnAuditFailure(t *testing.T) {
	t.Run("invalid hand-over record", func(t *testing.T) {
		_, authority, lease := nodeSlotsErrorsHeld(t)
		require.NoError(t, os.Mkdir(authority.handoverDir(), nodeSlotPrivateDirectoryMode))
		record := filepath.Join(authority.handoverDir(), nodeSlotsErrorsBadName)
		nodeSlotsErrorsWrite(t, record, nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)

		held, err := authority.Held(t.Context())
		require.ErrorContains(t, err, nodeSlotUnexpectedHandoverEntryErrorText)
		require.Nil(t, held, "an invalid hand-over record prevents publication of the lease list")

		require.NoError(t, os.Remove(record))
		held, err = authority.Held(t.Context())
		require.NoError(t, err)
		require.Equal(t, []NodeSlotLease{lease}, held)
	})
	t.Run("summary disagrees with leases", func(t *testing.T) {
		_, authority, _ := nodeSlotsErrorsHeld(t)
		summary := nodeSlotsErrorsSummary(t, authority)
		summary.Used = 0
		require.NoError(t, authority.writeSummary(summary))

		held, err := authority.Held(t.Context())
		require.ErrorContains(t, err, nodeSlotSummaryLeaseMismatchErrorText)
		require.Nil(t, held, "an inconsistent summary prevents publication of the lease list")
	})
}
