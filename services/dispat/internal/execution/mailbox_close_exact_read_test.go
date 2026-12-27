// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

type crowdedMailboxCloseTransport struct {
	transportx
	unreadable string
	patterns   []string
}

func (tr *crowdedMailboxCloseTransport) ListRemoteHeads(ctx context.Context, endpoint, pattern string) ([]gitx.RemoteHead, error) {
	tr.patterns = append(tr.patterns, pattern)
	switch pattern {
	case "refs/heads/dispat-*":
		return nil, gitx.ErrTransportLimit
	case tr.unreadable:
		return nil, errors.New("exact ref listing interrupted")
	default:
		return tr.transportx.ListRemoteHeads(ctx, endpoint, pattern)
	}
}

func TestMailboxCloseSettlesCrowdedNamespaceFromExactRemoteEvidence(t *testing.T) {
	fixture := newMailboxFixture(t)
	gone, kept := "dispat-close-absent", "dispat-close-retained"
	retained, err := assign(t.Context(), fixture.mailbox, probeAssignment("node-a", kept))
	require.NoError(t, err)
	leases := []gitx.BranchLease{
		{Branch: gone, ExpectedOld: retained},
		{Branch: kept, ExpectedOld: strings.Repeat("1", len(retained))},
	}
	transport := &crowdedMailboxCloseTransport{transportx: fixture.mailbox.remote,
		unreadable: "refs/heads/" + kept}
	fixture.mailbox.remote = transport

	outcomes, err := fixture.mailbox.Close(t.Context(), leases)
	require.NoError(t, err)
	require.ElementsMatch(t, []gitx.BranchOutcome{
		{Branch: gone, Result: gitx.BranchStale},
		{Branch: kept, Result: gitx.BranchStale},
	}, outcomes, "a partial exact listing does not settle the batch")
	heads, err := fixture.git.ListRemoteHeads(t.Context(), fixture.endpoint, "refs/heads/dispat-*")
	require.NoError(t, err)
	require.Equal(t, []gitx.RemoteHead{{Name: kept, OID: retained}}, heads)

	transport.unreadable = ""
	transport.patterns = nil
	outcomes, err = fixture.mailbox.Close(t.Context(), leases)
	require.NoError(t, err)
	require.ElementsMatch(t, []gitx.BranchOutcome{
		{Branch: gone, Result: gitx.BranchDeleted},
		{Branch: kept, Result: gitx.BranchStale},
	}, outcomes)
	require.ElementsMatch(t, []string{"refs/heads/dispat-*", "refs/heads/" + gone, "refs/heads/" + kept}, transport.patterns)
	require.Equal(t, retained, remoteChoreographyOID(t, fixture, kept))
}
