// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorktreeOrderNamesGarbageCollectionOnBothSidesOfAWait(t *testing.T) {
	const waiter = "removal or gc waits"
	const blocking = "removal or gc"
	const orders = "gc against fetches"
	require.Contains(t, worktreeAdmissionOrdersAll, orders)
	require.Contains(t, worktreeAdmissionWaitedText, waiter)
	require.True(t, strings.HasSuffix(worktreeAdmissionWaitedText, blocking))
}
