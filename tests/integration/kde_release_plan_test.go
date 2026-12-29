// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestKDERecordAndPagePlanOnlyExperimentsAndDocs(t *testing.T) {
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
	    "models":{"path":"pkg/models"},
	    "infra":{"path":"infra"}
	  }
	}`)
	repo.SeedPackage("docker", "dispat-alpine")
	repo.WriteFile("docker/dispat-alpine/dispat.yaml", "dependencies:\n  - provider: dispat\n    keep: true\n")
	for _, image := range []string{"dispat-debian", "dispat-dind", "dispat-ubuntu"} {
		repo.SeedPackage("docker", image)
	}
	repo.SeedPackage("packages", "cli")
	repo.SeedPackage("services", "dispat")
	repo.SeedPackage("pkg", "models")
	repo.SeedPackage(".", "infra")
	for _, file := range []string{"packages/docs/dispat.yaml", "tests/experiments/dispat.yaml"} {
		data, err := os.ReadFile("../../" + file)
		require.NoError(t, err)
		repo.WriteFile(file, string(data))
	}
	repo.Commit("chore: configure experiment release fixture")
	repo.WriteFile("tests/experiments/records/kde/record.json", "{}\n")
	repo.WriteFile("tests/experiments/records/adapt-kde.py", "# release reach fixture\n")
	repo.Commit("fix(experiments): ingest KDE experiment record")
	repo.WriteFile("packages/docs/docs/internals/experiments.mdx", "# Release experiments\n\n## KDE library changes\n")
	repo.Commit("fix(docs): show verified KDE experiment measurements")

	result := repo.StatusOK("--log-format", "json")
	seen := map[string]bool{}
	changed := map[string]bool{}
	for _, event := range result.Events {
		name := event.Str("package")
		if name == "" || event.Str("version") == "" {
			continue
		}
		seen[name] = true
		if strings.Contains(event.Str("version"), " -> ") {
			require.Equal(t, "● changed", event.Str("message"), name)
			changed[name] = true
		} else {
			require.Equal(t, "unchanged", event.Str("message"), name)
		}
	}
	require.Equal(t, map[string]bool{"docs": true, "experiments": true}, changed, result.Stdout)
	require.Equal(t, map[string]bool{
		"cli": true, "dispat": true, "dispat-alpine": true, "dispat-debian": true,
		"dispat-dind": true, "dispat-ubuntu": true, "docs": true, "experiments": true,
		"infra": true, "models": true,
	}, seen, result.Stdout)
	require.Empty(t, repo.TagList())
}
