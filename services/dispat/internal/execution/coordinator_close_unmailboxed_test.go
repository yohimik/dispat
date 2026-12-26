// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

// A ref owned under a node the run holds no mailbox for, as the first
// node's own ledger before its canonical mailbox is registered, is reported
// by the close, never dropped and never a panic.
func TestCloseReportsARefOwnedUnderANodeWithoutAMailbox(t *testing.T) {
	fixture := newMailboxFixture(t)
	coordinator := NewCoordinator("run", "plan", "generation", LocalNode{Name: "first", Capacity: 1},
		[]Link{{Name: "peer", Endpoint: fixture.endpoint}}, map[string]*GitMailbox{"peer": fixture.mailbox},
		fixture.signer, Timeouts{}, TransferLimits{MaxManifestBytes: 1 << 20}, zerolog.Nop())
	ledger := FormatChoreographyLedgerBranch("run")
	coordinator.recordOwnedRef(t.Context(), ownedRefStep{node: "first", branch: ledger,
		oid: "0123456789012345678901234567890123456789"})

	err := coordinator.Close(t.Context())

	require.Equal(t, CodeTransportRetained, config.DiagnosticCode(err))
	require.ErrorContains(t, err, ledger)
}
