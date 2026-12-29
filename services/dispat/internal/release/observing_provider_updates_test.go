// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestRunAnnounceReceivesLiveProviderUpdates(t *testing.T) {
	for _, tc := range []struct {
		name         string
		dependencies string
		isCatchUp    bool
		hasFailure   bool
	}{
		{name: "same run", dependencies: "provider: 1.0.0 -> 1.0.1"},
		{name: "catch-up", dependencies: "provider: 1.0.1 -> 1.0.1", isCatchUp: true},
		{name: "failed provider omitted", dependencies: "provider: 1.0.0 -> 1.0.1", hasFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			providers := []string{"provider"}
			if tc.hasFailure {
				providers = append(providers, "broken")
			}
			p := mkPlan(planSpec{
				Names:   append(append([]string(nil), providers...), "consumer"),
				Deps:    map[string][]string{"consumer": providers},
				OwnBump: map[string]ccme.Bump{"consumer": ccme.BumpPatch},
			})

			root := t.TempDir()
			for name, rel := range p.Releases {
				rel.Pkg.Dir = filepath.Join(root, name)
				require.NoError(t, os.Mkdir(rel.Pkg.Dir, 0o755))
				rel.Channel, rel.BaselineChannel = "stable", "stable"
				space := *rel.Pkg.Space
				space.BuildScript = []string{":"}
				space.PublishScript = []string{":"}
				rel.Pkg.Space = &space
			}

			provider := p.Releases["provider"]
			if tc.isCatchUp {
				provider.Current = provider.Next
				provider.HasBaseline = true
				provider.Baseline = provider.Next
				provider.Bump = ccme.BumpNone
				provider.NewWork = false
				provider.Tagged = true
			}
			if tc.hasFailure {
				p.Releases["broken"].Pkg.Space.BuildScript = []string{"exit 1"}
			}

			consumer := p.Releases["consumer"]
			consumer.Updates = nil
			fillUpdates(p)
			consumer.Pkg.Space.PublishScript = []string{": > published"}
			consumer.Pkg.Space.AnnounceScript = []string{`test -f published &&
printf '%s\n' \
	"packages=$DISPAT_UPDATED_PACKAGES" \
	"version=$DISPAT_UPDATED_PROVIDER_NEW_VERSION" \
	"channel=$DISPAT_UPDATED_PROVIDER_CHANNEL" \
	"tag=$DISPAT_UPDATED_PROVIDER_TAG" \
	"dependencies=$DISPAT_DEPENDENCIES" \
	"broken_version=${DISPAT_UPDATED_BROKEN_NEW_VERSION-unset}" \
	"broken_channel=${DISPAT_UPDATED_BROKEN_CHANNEL-unset}" \
	"broken_tag=${DISPAT_UPDATED_BROKEN_TAG-unset}" > announced.env`}

			exec := NewExecutor(clock.System{}, Executor{
				Runner:             &script.ShellRunner{},
				Tagger:             &fakeTagger{},
				BuildConcurrency:   1,
				PublishConcurrency: 1,
				Log:                zerolog.Nop(),
			})
			results := exec.Run(t.Context(), p)
			require.Equal(t, StatusPublished, results["consumer"].Status, "%v", results["consumer"].Err)
			if tc.isCatchUp {
				require.NotContains(t, results, "provider", "this run did not publish the catch-up version")
			} else {
				require.Equal(t, StatusPublished, results["provider"].Status)
			}
			if tc.hasFailure {
				require.Equal(t, StatusFailed, results["broken"].Status)
				require.Equal(t, "build", results["broken"].FailedStage)
			}

			output, err := os.ReadFile(filepath.Join(consumer.Pkg.Dir, "announced.env"))
			require.NoError(t, err)
			require.Equal(t, "packages=PROVIDER\n"+
				"version=1.0.1\n"+
				"channel=stable\n"+
				"tag=provider@1.0.1\n"+
				"dependencies="+tc.dependencies+"\n"+
				"broken_version=unset\n"+
				"broken_channel=unset\n"+
				"broken_tag=unset\n", string(output))
		})
	}
}
