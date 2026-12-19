//go:build !windows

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

// TestExecutionIncludeNamingAFileOfARootPackageIsCompared: the repository
// root is the folder of `root`, a package `b` does not read, and something
// else rewrites the root's lockfile once both were built, which withholds
// `root` with E227 where the run reaches its check. A commit.include that names the lockfile itself names
// it deeper than its holder's folder, the root, so it is a shared input of
// every package: `b` is withheld too. An include of the root, `.`, names it
// only through the folder of its holder, which leaves it to `root`: `b` is
// published (§28.6).
func TestExecutionIncludeNamingAFileOfARootPackageIsCompared(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		include    string
		isReported bool
	}{
		{name: "the lockfile named", include: "pnpm-lock.yaml", isReported: true},
		{name: "the root named", include: "."},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := harness.New(t)
			mailbox := executionMailbox(t)
			gates := t.TempDir()
			gated := func(name string) string { return harness.ShQuote(filepath.Join(gates, name)) }
			cfg := harness.BaseFile(4, 4)
			cfg.Scripts = map[string]models.Script{
				"build": {executionRecordingScript},
				"gate": {`[ "$DISPAT_PACKAGE" != b ] || { touch ` + gated("b.checking") + " && " +
					lockLossWait("[ -f "+gated("foreign.done")+" ]") + "; }"},
				"publish": {"echo publishing"},
			}
			flow := &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
				Publish: []string{"publish"}}
			cfg.Spaces = map[string]models.SpaceConfig{"apps": {Path: models.PathList{"packages"}, Flow: flow}}
			cfg.Packages = map[string]models.PackageConfig{"root": {Path: ".", Flow: flow}}
			cfg.Commit = &models.CommitConfig{Include: []string{scenario.include}}
			cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
			cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
				Concurrency: models.Int(failedInputsFirstNodeCapacity),
				Workers:     []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
				Timeouts:    &models.ExecutionTimeoutsConfig{Preflight: 30}}
			repo.WriteConfigModel(cfg)
			repo.WriteFile("package.json", `{"name": "@acme/root", "version": "1.0.0"}`)
			repo.WriteFile("pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
			repo.WriteFile("packages/b/package.json", `{"name": "@acme/b", "version": "1.0.0"}`)
			repo.Commit("chore: lay out the workspace")
			for _, name := range []string{"root", "b"} {
				tagExecutionBaseline(repo, name, executionPrepareBaseline)
			}
			repo.WriteFile("own.txt", "own\n")
			repo.WriteFile("packages/b/own.txt", "own\n")
			repo.Commit("fix(root,b): changes of their own")
			foreign := startForeignWriter(filepath.Join(gates, "b.checking"), repo.Path("pnpm-lock.yaml"),
				filepath.Join(gates, "foreign.done"))
			rig := newExecutionRigOver(t, repo, mailbox)
			workers := rig.startWorkers([]string{executionNode}, 2)

			res := rig.release()

			stopAll(t, workers)
			require.NoError(t, <-foreign)
			require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			if !scenario.isReported {
				assert.True(t, harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, "root"),
					"the lockfile is the root package's own input\nstdout:\n%s", res.Stdout)
			}
			assert.Equal(t, scenario.isReported,
				harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, "b"),
				"stdout:\n%s", res.Stdout)
			assert.Equal(t, !scenario.isReported, repo.IsTagged("b@1.0.1"), "tags: %v", repo.TagList())
		})
	}
}
