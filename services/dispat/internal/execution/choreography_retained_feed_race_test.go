// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// ledgerAdvancingTransport lists the remote like the real transport, and
// before one chosen listing of the run's ledger branch lets the first node
// append an event, as a busy run does while a node verifies its graph.
type ledgerAdvancingTransport struct {
	transportx
	listings  int
	advanceAt int
	advance   func(context.Context) error
}

func (t *ledgerAdvancingTransport) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	if strings.Contains(pattern, choreographyLedgerBranchPrefixForCount) {
		t.listings++
		if t.listings == t.advanceAt {
			if err := t.advance(ctx); err != nil {
				return nil, err
			}
		}
	}
	return t.transportx.ListRemoteHeads(ctx, remote, pattern)
}

// TestRetainedFeedOpensWhileTheLedgerAdvances: a node opening a run reads
// the graph's task refs, which takes a while for a wide graph, and then the
// ledger tip. The first node appends events meanwhile, so that tip can be
// newer than the ledger history the node fetched for the graph. The node
// fetches the tip it read before walking it, instead of failing to open the
// run with a missing object on every poll.
func TestRetainedFeedOpensWhileTheLedgerAdvances(t *testing.T) {
	remote, persist, binding, _ := newChoreographyLedgerFixture(t)
	options := func(mailbox *GitMailbox) RetainedChoreographyFeedOptions {
		return RetainedChoreographyFeedOptions{Mailbox: mailbox, Binding: binding,
			BootstrapOID: persist.opts.BootstrapOID, MaxDocumentBytes: 1 << 20, MaxTagBytes: 1 << 20}
	}
	counting := remote.second(t)
	counter := &ledgerAdvancingTransport{transportx: counting.mailbox.remote,
		advance: func(context.Context) error { return nil }}
	counting.mailbox.remote = counter
	_, err := ReadRetainedChoreographyIdentity(t.Context(), options(counting.mailbox))
	require.NoError(t, err)
	require.Positive(t, counter.listings)

	peer := remote.second(t)
	advancing := &ledgerAdvancingTransport{transportx: peer.mailbox.remote, advanceAt: counter.listings,
		advance: func(ctx context.Context) error {
			_, err := persist.StopClaims(ctx)
			return err
		}}
	peer.mailbox.remote = advancing
	identity, err := ReadRetainedChoreographyIdentity(t.Context(), options(peer.mailbox))
	require.NoError(t, err, "the newer ledger tip is fetched before its history is read")
	require.Equal(t, persist.opts.InitializationCompleteOID, identity.InitializationCompleteOID)
	require.Equal(t, counter.listings, advancing.listings)
}
