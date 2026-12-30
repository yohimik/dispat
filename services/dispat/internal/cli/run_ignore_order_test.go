// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIgnoreOrderBelongsToRun(t *testing.T) {
	require.Equal(t, []string{"run"}, flagOwners("ignore-order"))
	for _, command := range []string{"run", "lint"} {
		var out, diagnostics bytes.Buffer
		require.Zero(t, Run([]string{command, "--help"}, &out, &diagnostics))
		require.Contains(t, diagnostics.String(), "--ignore-order")
		require.Contains(t, diagnostics.String(), "without waiting for providers")
	}
}
