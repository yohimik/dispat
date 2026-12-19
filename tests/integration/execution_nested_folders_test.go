//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// nestedFolderCase is one layout of
// TestExecutionNestedPackageFolderIsNotTheHostCommands: each package's folder, the
// packages whose publication commands run until inner's build or its
// publication command has happened, and whether publications overlap.
type nestedFolderCase struct {
	name                    string
	folders                 map[string]string
	waiting                 []string
	isOverlap               bool
	isWaitingForPublication bool
}

// TestExecutionNestedPackageFolderIsNotTheHostCommands: `inner`'s folder
// lies in `host`'s, and `inner` is versioned and built while `host`'s
// publication command runs: with `execution.overlapPublications` on, and with
// it off, where `host` publishes before `inner` in the repository's one chain
// of publications. A capture keeps a running command's folder as its check
// read it, less the package folders nested in it, which are not the
// command's: so `inner` is built from its own version edit, its checks take
// nothing in its folder for `host`'s command, and the run publishes both,
// also for a root `host`, and three levels deep, where `middle`'s command
// runs too.
func TestExecutionNestedPackageFolderIsNotTheHostCommands(t *testing.T) {
	nested := map[string]string{"host": "packages/libs/host", "inner": "packages/libs/host/inner"}
	for _, scenario := range []nestedFolderCase{
		{name: "host waits for inner's build", folders: nested, waiting: []string{"host"}, isOverlap: true},
		{name: "host waits for inner's publication command", folders: nested, waiting: []string{"host"},
			isOverlap: true, isWaitingForPublication: true},
		{name: "host waits for inner's build, overlap off", folders: nested, waiting: []string{"host"}},
		{name: "a root host waits for inner's build",
			folders: map[string]string{"host": ".", "inner": "packages/libs/inner"}, waiting: []string{"host"},
			isOverlap: true},
		{name: "three levels, host and middle wait for inner's build",
			folders: map[string]string{"host": "packages/libs/host", "middle": "packages/libs/host/middle",
				"inner": "packages/libs/host/middle/inner"}, waiting: []string{"host", "middle"}, isOverlap: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			runNestedFolderCase(t, scenario)
		})
	}
}

// runNestedFolderCase is one case of
// TestExecutionNestedPackageFolderIsNotTheHostCommands.
func runNestedFolderCase(t *testing.T, scenario nestedFolderCase) {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	gate := t.TempDir()
	marker := func(name string) string { return harness.ShQuote(filepath.Join(gate, name)) }
	awaited := marker("inner.built")
	if scenario.isWaitingForPublication {
		awaited = marker("inner.published")
	}
	var started, publish []string
	for _, name := range scenario.waiting {
		started = append(started, "[ -f "+marker(name+".publishing")+" ]")
		publish = append(publish, name+") touch "+marker(name+".publishing")+" && "+lockLossWait("[ -f "+awaited+" ]")+" ;;")
	}
	publish = append(publish, "inner) touch "+marker("inner.published")+" ;;")
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{
		"build": {executionRecordingScript + `
if [ "$DISPAT_PACKAGE" = inner ]; then cat package.json > ` + marker("inner.manifest") +
			` && touch ` + marker("inner.built") + `; fi`},
		"beforeall": {`[ "$DISPAT_PACKAGE" != inner ] || { ` + lockLossWait(strings.Join(started, " && ")) + `; }`},
		"publish":   {"case \"$DISPAT_PACKAGE\" in\n" + strings.Join(publish, "\n") + "\nesac"},
	}
	flow := &models.SpaceFlowConfig{BeforeAll: []string{"beforeall"}, Build: []string{"build"},
		Publish: []string{"publish"}}
	versions := &models.AutoVersionConfig{Range: "exact"}
	cfg.Packages = map[string]models.PackageConfig{}
	for name, folder := range scenario.folders {
		cfg.Packages[name] = models.PackageConfig{Path: folder, AutoVersion: versions, Flow: flow}
	}
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv:           executionSecretEnv,
		Concurrency:         models.Int(4),
		OverlapPublications: scenario.isOverlap,
		Workers:             []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:            &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.WriteConfigModel(cfg)
	for name, folder := range scenario.folders {
		repo.WriteFile(path.Join(folder, "package.json"), `{"name": "@acme/`+name+`", "version": "1.0.0"}`)
	}
	repo.Commit("chore: lay out the workspace")
	for name, folder := range scenario.folders {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
		repo.WriteFile(path.Join(folder, "own.txt"), name+"\n")
	}
	repo.Commit("fix: changes of their own")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 2)

	res := rig.release()

	stopAll(t, workers)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	manifest, err := os.ReadFile(filepath.Join(gate, "inner.manifest"))
	require.NoError(t, err)
	assert.Contains(t, string(manifest), `"version": "1.0.1"`, "inner is built from its own version edit")
	assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
		"nothing is reported\nstdout:\n%s", res.Stdout)
	assert.False(t, harness.IsCodePresent(executionEvents(res), publishOverlapInputChangedCode), "stdout:\n%s", res.Stdout)
	for name := range scenario.folders {
		assert.True(t, repo.IsTagged(name+"@1.0.1"), "tags: %v", repo.TagList())
	}
}
