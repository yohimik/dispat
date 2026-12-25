// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// A task graph that stopped without failing a package still fails the run,
// and the results reach the caller in every case.
func TestCompleteReleaseReportsWhatStoppedTheTaskGraph(t *testing.T) {
	errStopped := errors.New("local node capacity did not become available")
	core := &plan.Release{Pkg: &model.Package{Name: "core", Space: &model.Space{Name: "libs"}},
		Next: ccme.Version{Major: 1}}
	pl := &plan.Plan{Order: []string{"core"}, Releases: map[string]*plan.Release{"core": core}}
	for name, tc := range map[string]struct {
		status  release.Status
		failure string
	}{
		"a cancelled package": {status: release.StatusCancelled, failure: errStopped.Error()},
		"a failed package":    {status: release.StatusFailed, failure: "1 package(s) failed"},
	} {
		t.Run(name, func(t *testing.T) {
			settings := &config.File{Run: &models.RunConfig{}}
			a := newTestApp(t.TempDir(), settings, zerolog.Nop())
			results := map[string]*release.Result{"core": {Name: "core", Status: tc.status}}
			isCleaned := false
			returned, err := a.completeRelease(t.Context(), pl, results, &runHooks{cfg: settings, log: zerolog.Nop()},
				nil, nil, func() error { isCleaned = true; return nil }, nil, time.Now(), errStopped)
			require.ErrorIs(t, err, errStopped)
			require.ErrorContains(t, err, tc.failure)
			require.Equal(t, results, returned)
			require.True(t, isCleaned, "the release locks are given back")
		})
	}
}
