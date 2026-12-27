// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func recordPreflightWitness(cfg *models.File, path string) {
	cfg.Scripts["hook"] = models.Script{"echo hook >> " + shellQuote(path)}
	cfg.Scripts["build"] = models.Script{"echo build >> " + shellQuote(path)}
	cfg.Run = &models.RunConfig{BeforeAll: []string{"hook"}, PostAll: []string{"hook"}}
}

// A second source has an older receipt waiting to be recorded. An invalid
// checkpoint must be refused even before that otherwise valid recovery push.
func TestFleetE340RefusesCheckpointBeforeEffects(t *testing.T) {
	fleet := newDetachedFleet(t, "sdk", "api", "web")
	witness := fleet.published + ".preflight"
	cfg := fleet.config("sdk", "api", "web")
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Branch: harness.DefaultBranch}
	cfg.RepositoryOverrides = map[string]models.RepositoryOverrideConfig{
		"api-source": {Commit: &models.CommitConfig{Enabled: models.Bool(true)}},
		"web-source": {Commit: &models.CommitConfig{Enabled: models.Bool(true)}},
	}
	recordPreflightWitness(&cfg, witness)
	fleet.write(cfg)
	prior := harness.Clone(t, fleet.remotes["sdk"])
	writeReceiptByHand(t, prior, "sdk", "0.1.0", prior.Git("rev-parse", "HEAD"))
	before := fleet.control.Git("rev-parse", "HEAD")
	res := fleet.control.CommandEnv(append(fileProtocolEnv(), harness.LockEnabled...))
	require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.NoFileExists(t, witness)
	assert.Empty(t, fleet.publishedPackages(t))
	assert.Equal(t, before, fleet.control.Git("rev-parse", "HEAD"))
	for _, name := range []string{"sdk", "api", "web"} {
		assert.Empty(t, polyrepoTags(fleet.control, "sources/"+name), "no local tag for %s", name)
		assert.Empty(t, fleet.remoteTags(t, name), "no remote tag or stranded lock for %s", name)
	}
	assert.Empty(t, bareGit(t, fleet.controlRemote, "tag", "--list"))
	assert.Equal(t, "refs/dispat/receipts/sdk@0.1.0",
		remoteRefsUnder(fleet.control, fleet.remotes["sdk"], "refs/dispat/receipts"))

	refusals := preflightRefusals(res)
	require.Len(t, refusals, 1, "stdout:\n%s", res.Stdout)
	assert.Equal(t, "E340", refusals[0].Str("code"))
	assert.Equal(t, []string{"E340"}, eventStrings(refusals[0], "codes"))
	assert.Equal(t, []string{"api-source", "web-source"}, eventStrings(refusals[0], "repositories"))
	assert.Equal(t, []string{"repositoryOverrides.api-source.commit.push", "repositoryOverrides.web-source.commit.push"},
		eventStrings(refusals[0], "settings"))
	assert.Contains(t, refusals[0].Str("error"), "repository control pushes a checkpoint naming its release of api")
	assert.Contains(t, refusals[0].Str("error"), "repository control pushes a checkpoint naming its release of web")
	requireNoDiagnostic(t, res, "E335")
}

func TestChoreographyE340RefusesUnfetchableLinkBeforeEffects(t *testing.T) {
	for _, row := range []struct {
		name       string
		branchless bool
		setting    string
	}{
		{name: "provider keeps its record local", setting: "commit.push in sdk's own configuration"},
		{name: "pushing provider has no verification branch", branchless: true,
			setting: "commit.branch in sdk's own configuration, or a branch in the fleet roster"},
	} {
		t.Run(row.name, func(t *testing.T) {
			fleet := crossRepositoryFleet(t)
			witness := filepath.Join(t.TempDir(), "hooks-and-builds")
			log := filepath.Join(t.TempDir(), "publications")
			fleet.writeConfig("api", func(cfg *models.File) {
				cfg.Dependencies = models.Dependencies{{Consumer: "api-pkg", Provider: "sdk-pkg"}}
				cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true, Branch: harness.DefaultBranch}
				if row.branchless {
					cfg.Repositories[0].Branch = ""
				}
				cfg.Scripts["publish"] = models.Script{publishCountScript(log)}
				recordPreflightWitness(cfg, witness)
			})
			fleet.writeConfig("sdk", func(cfg *models.File) {
				if row.branchless {
					cfg.Commit = &models.CommitConfig{Enabled: models.Bool(true), Push: true}
				}
				cfg.Scripts["publish"] = models.Script{publishCountScript(log)}
				recordPreflightWitness(cfg, witness)
			})
			fleet.peer("api").Commit("chore: configure the linked release")
			fleet.push("api")
			fleet.peer("sdk").Commit("fix(sdk-pkg): prepare a release")
			fleet.push("sdk")
			fleet.follow("api", "sdk")
			api, sdk := fleet.peer("api"), fleet.peer("sdk")
			res := api.CommandEnv(append(fileProtocolEnv(), harness.LockEnabled...), "--package", "*")

			require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.NoFileExists(t, witness)
			assert.NoFileExists(t, log)
			assert.Empty(t, api.TagList())
			assert.Empty(t, tagsIn(api.Repo, ".links/sdk"))
			assert.Empty(t, bareGit(t, api.remote, "tag", "--list"))
			assert.Empty(t, bareGit(t, sdk.remote, "tag", "--list"))
			refusals := preflightRefusals(res)
			require.Len(t, refusals, 1, "stdout:\n%s", res.Stdout)
			assert.Contains(t, eventStrings(refusals[0], "repositories"), "sdk")
			assert.Contains(t, eventStrings(refusals[0], "settings"), row.setting)
			assert.Contains(t, eventStrings(refusals[0], "codes"), "E340")
			if row.branchless {
				assert.Contains(t, eventStrings(refusals[0], "codes"), "E337")
			}
			assert.Contains(t, refusals[0].Str("error"), "repository api")
			assert.Contains(t, refusals[0].Str("error"), "package api-pkg")
			requireNoDiagnostic(t, res, "E335")
		})
	}
}
