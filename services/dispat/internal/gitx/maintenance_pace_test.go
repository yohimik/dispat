// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFetchRunsAutomaticMaintenanceOncePerPaceInterval: however many fetches
// one repository makes within the pace interval, automatic maintenance runs
// once, attached to the first.
func TestFetchRunsAutomaticMaintenanceOncePerPaceInterval(t *testing.T) {
	for _, fetches := range []int{3, 24} {
		f := newTransportFixture(t)
		ctx := t.Context()
		runGit(t, f.root, "config", "maintenance.auto", "true")
		require.NoError(t, f.git.PushCreate(ctx, f.bare, f.first, "dispat-worker-pace"))
		trace := filepath.Join(t.TempDir(), "git-trace.json")
		t.Setenv("GIT_TRACE2_EVENT", trace)
		for range fetches {
			require.NoError(t, f.git.FetchRefs(ctx, f.bare, []string{"dispat-worker-pace"}))
		}
		assert.Equal(t, 1, countAttachedMaintenanceRuns(t, trace), "%d fetches", fetches)
		assert.Equal(t, "true", strings.TrimSpace(runGit(t, f.root, "config", "--get", "maintenance.auto")))
	}
}

func TestAutomaticMaintenancePacerAllowsOneRunPerRepositoryAndInterval(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	pacer := newAutomaticMaintenancePacer(func() time.Time { return now })
	fetch := []string{"fetch", "--no-tags"}
	assert.Empty(t, pacer.maintenanceOptions("/repo/a", fetch))
	assert.Equal(t, automaticMaintenanceOffOptions, pacer.maintenanceOptions("/repo/a", fetch))
	assert.Empty(t, pacer.maintenanceOptions("/repo/b", fetch), "another repository keeps its own interval")
	assert.Empty(t, pacer.maintenanceOptions("/repo/a", []string{"push"}), "only a fetch is paced")
	now = now.Add(automaticMaintenancePaceSeconds*time.Second - time.Second)
	assert.Equal(t, automaticMaintenanceOffOptions, pacer.maintenanceOptions("/repo/a", fetch))
	now = now.Add(time.Second)
	assert.Empty(t, pacer.maintenanceOptions("/repo/a", fetch))
}

func TestAutomaticMaintenancePacerForgetsRepositoriesWhoseIntervalPassed(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	pacer := newAutomaticMaintenancePacer(func() time.Time { return now })
	fetch := []string{"fetch", "--no-tags"}
	const checkouts = 64
	for checkout := range checkouts {
		assert.Empty(t, pacer.maintenanceOptions(fmt.Sprintf("/task/%d", checkout), fetch))
	}
	assert.Len(t, pacer.last, checkouts)
	now = now.Add(automaticMaintenancePaceSeconds * time.Second)
	assert.Empty(t, pacer.maintenanceOptions("/task/next", fetch))
	assert.Len(t, pacer.last, 1, "only the repository inside its interval is kept")
}

// TestPacedFetchSaysItRanWithoutMaintenance: a fetch that skips automatic
// maintenance because its repository ran it within the pace interval says
// so at trace level; the fetch that ran it says nothing.
func TestPacedFetchSaysItRanWithoutMaintenance(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	require.NoError(t, f.git.PushCreate(ctx, f.bare, f.first, "dispat-worker-paced"))
	var lines bytes.Buffer
	f.git.Log = zerolog.New(&lines).Level(zerolog.TraceLevel)

	require.NoError(t, f.git.FetchRefs(ctx, f.bare, []string{"dispat-worker-paced"}))
	first := lines.String()
	require.NoError(t, f.git.FetchRefs(ctx, f.bare, []string{"dispat-worker-paced"}))

	assert.NotContains(t, first, automaticMaintenancePacedText)
	assert.Contains(t, strings.TrimPrefix(lines.String(), first), automaticMaintenancePacedText)
}
