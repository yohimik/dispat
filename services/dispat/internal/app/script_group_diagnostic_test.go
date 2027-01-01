// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestLocalScriptGroupSamePathWritesAllowTheConsumer(t *testing.T) {
	work := localGroupFixture(t, func(_ context.Context, dir, command string, _ []string) error {
		return os.WriteFile(filepath.Join(dir, "same"), []byte(command), 0600)
	})
	var out bytes.Buffer
	work.app.log = zerolog.New(zerolog.SyncWriter(&out))
	// One slot fixes the last writer. The second member may replace the
	// same file without reporting an integrity failure or skipping the consumer.
	report, err := work.app.runSweep(t.Context(), work.pl, work.pl.Order, work, sweepOptions{Budget: 1})
	require.NoError(t, err)
	require.Empty(t, report.FailedPackages)
	require.Empty(t, report.SkippedBy)
	require.Equal(t, 2, report.Ran)
	for pkg, want := range map[string]string{"a": "two --watch", "b": "run lint --watch"} {
		data, err := os.ReadFile(filepath.Join(work.covered[pkg].Pkg.Dir, "same"))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
	require.NotContains(t, out.String(), "package failed")
}
