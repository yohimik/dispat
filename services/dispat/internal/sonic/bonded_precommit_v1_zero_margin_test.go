//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package sonic

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBondedV1PrecommitZeroMarginKeepsExclusiveCutoff(t *testing.T) {
	node := newPrecommitTestNode(t, false)
	ctx := t.Context()
	request := node.request
	request.InclusionMarginSeconds = 0

	node.headers[node.head] = node.header(node.head, node.phase.Deadline-1)
	quote, err := node.CheckPrecommit(ctx, request)
	require.NoError(t, err)
	require.NotZero(t, quote.Commitment)
	require.Equal(t, node.phase.Deadline, quote.Deadline)

	node.headers[node.head] = node.header(node.head, quote.Deadline)
	_, err = node.CommitPrecommit(ctx, request)
	require.ErrorIs(t, err, errBondedV1Precommit)
	require.ErrorContains(t, err, "exclusive deadline")
	require.Zero(t, node.signed)
	require.Empty(t, node.sent)
}
