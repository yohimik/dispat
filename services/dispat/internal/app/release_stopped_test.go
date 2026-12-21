// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// A task graph that stopped without failing a package still fails the run,
// and the results reach the caller in every case.
func TestCompleteReleaseReportsWhatStoppedTheTaskGraph(t *testing.T) {
	errStopped := errors.New("local node capacity did not become available")
	for name, status := range map[string]release.Status{
		"a cancelled package": release.StatusCancelled,
		"a failed package":    release.StatusFailed,
	} {
		t.Run(name, func(t *testing.T) {
			settings := &config.File{Run: &models.RunConfig{}}
			a := New(t.TempDir(), settings, zerolog.Nop())
			results := map[string]*release.Result{"core": {Name: "core", Status: status}}
			isCleaned := false
			returned, err := a.completeRelease(t.Context(), &plan.Plan{}, results, &runHooks{cfg: settings, log: zerolog.Nop()},
				nil, nil, func() error { isCleaned = true; return nil }, nil, time.Now(), errStopped)
			require.ErrorIs(t, err, errStopped)
			require.Equal(t, results, returned)
			require.True(t, isCleaned, "the release locks are given back")
		})
	}
}
