// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestExperimentReleasePlanReachesDocsFromAnImageOrHarness(t *testing.T) {
	docsConfig, err := os.ReadFile("../../packages/docs/dispat.yaml")
	require.NoError(t, err)
	for _, scenario := range []struct {
		name            string
		header          string
		source          string
		wantImage       bool
		wantExperiments bool
		wantDocs        bool
	}{
		{
			name: "docs only", header: "fix(docs): update the documentation",
			source: "packages/docs/fix.txt", wantDocs: true,
		},
		{
			name: "harness", header: "fix(experiments)^: update a campaign",
			source: "tests/experiments/fix.txt", wantExperiments: true, wantDocs: true,
		},
		{
			name: "image", header: "fix(dispat-alpine)^: update the image",
			source: "docker/dispat-alpine/fix.txt", wantImage: true, wantExperiments: true, wantDocs: true,
		},
		{
			name: "service with reach", header: "fix(dispat)+2: update the service and its experiments",
			source: "services/dispat/fix.txt", wantImage: true, wantExperiments: true, wantDocs: true,
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := harness.New(t)
			repo.WriteConfig(`{
			  "versionGroups": {"cli": {"versioning": "fixedMajorMinor"}},
			  "spaces": {
			    "docker": {"path":["docker"], "isBuildWaitingPublish":true},
			    "packages": {"path":["packages"]}
			  },
			  "packages": {
			    "experiments":{"path":"tests/experiments"},
			    "dispat":{"path":"services/dispat"},
			    "infra":{"path":"infra"}
			  }
			}`)
			repo.SeedPackage("docker", "dispat-alpine")
			repo.WriteFile("docker/dispat-alpine/dispat.yaml", `dependencies:
  - provider: dispat
    keep: true
`)
			repo.SeedPackage("packages", "cli")
			repo.SeedPackage("services", "dispat")
			repo.SeedPackage(".", "infra")
			repo.WriteFile("packages/docs/dispat.yaml", string(docsConfig))
			repo.WriteFile("tests/experiments/dispat.yaml", `versioning: independent
tagFormat: tests/experiments/v{version}
isBuildWaitingPublish: true
dependencies:
  - provider: dispat-alpine
    keep: true
`)
			repo.Commit("chore: configure the release packages")
			repo.WriteFile(scenario.source, "fixture update")
			repo.Commit(scenario.header)
			result := repo.StatusOK("--log-format", "json")
			planned := map[string]string{}
			var order []string
			for _, event := range result.Events {
				name := event.Str("package")
				if event.Str("version") == "" {
					continue
				}
				switch name {
				case "dispat-alpine", "experiments", "docs":
					planned[name] = event.Str("message")
					order = append(order, name)
				}
			}
			for name, changed := range map[string]bool{
				"dispat-alpine": scenario.wantImage,
				"experiments":   scenario.wantExperiments,
				"docs":          scenario.wantDocs,
			} {
				if changed {
					assert.Contains(t, planned[name], "changed", name)
				} else {
					assert.Equal(t, "unchanged", planned[name], name)
				}
			}
			assert.Equal(t, []string{"dispat-alpine", "experiments", "docs"}, order, result.Stdout)
			assert.Empty(t, repo.TagList())
		})
	}
}
