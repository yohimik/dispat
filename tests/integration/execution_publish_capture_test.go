// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distributed execution: a build dispatched while a provider's
// publication command writes a file of its own in its folder is built from
// that folder as it then is, and what the command writes there, whether it
// removes the file again or leaves it, is the publication's own output rather
// than a change to the consumer's inputs.

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// publicationCaptureCase is one shape of assets' publication command: whether
// it removes the file it wrote before it ends, and whether the run lets the
// commands of one repository overlap.
type publicationCaptureCase struct {
	name      string
	isRemoved bool
	isOverlap bool
}

// publicationCaptureScript is assets' publication command: it writes
// publishing.tmp into assets' folder, waits (bounded) until app's build has
// started, and removes the file again when the case says so.
func publicationCaptureScript(gate string, isRemoved bool) string {
	quoted := harness.ShQuote(gate)
	removal := ""
	if isRemoved {
		removal = "\n  rm -f publishing.tmp"
	}
	return `if [ "$DISPAT_PACKAGE" = assets ]; then
  printf 'written while publishing\n' > publishing.tmp
  ` + lockLossWait("[ -f "+quoted+"/app.building ]") + removal + `
fi`
}

// TestExecutionBuildDispatchedDuringAPublicationReadsItsFolderAsChecked:
// assets' publication command writes a file into assets' folder and app's
// build, which reads every provider's folder, is dispatched while that command
// runs. app is built from assets' folder as assets' check read it, so after
// that check, and app's own check takes every path of that folder for the
// command's while it runs and expects what it left once it ended, the file it
// removed again or left behind included: nobody is withheld and every package
// is recorded, with execution.overlapPublications off and on.
func TestExecutionBuildDispatchedDuringAPublicationReadsItsFolderAsChecked(t *testing.T) {
	for _, scenario := range []publicationCaptureCase{
		{name: "removed, overlap off", isRemoved: true},
		{name: "left behind, overlap off"},
		{name: "removed, overlap on", isRemoved: true, isOverlap: true},
		{name: "left behind, overlap on", isOverlap: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			gate := t.TempDir()
			rig := newExecutionWorkspace(t, func(*harness.Repo) string {
				return executionRecordingScript + `
if [ "$DISPAT_PACKAGE" = app ]; then touch ` + harness.ShQuote(gate) + `/app.building; fi`
			}, func(cfg *models.File) {
				cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
				cfg.Scripts["publish"] = models.Script{publicationCaptureScript(gate, scenario.isRemoved)}
				// assets' command holds a first-node slot until app is
				// building, and app's build follows ui's and docs' version
				// frames, which need a slot of their own: with one slot a
				// command that starts before them waits for a build that
				// waits for it.
				cfg.Execution.Concurrency = models.Int(publishOverlapCapacity)
				cfg.Execution.OverlapPublications = scenario.isOverlap
			})
			workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

			res := rig.release()

			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
				"no build was described by a file a running publication wrote\nstdout:\n%s", res.Stdout)
			for _, name := range executionWorkspacePackages {
				assert.True(t, rig.repo.IsTagged(name+"@0.1.0"), "%s is recorded", name)
			}
			stopAll(t, workers)
		})
	}
}

// groupFrameProviderBuildWindow is how long the provider's build occupies
// its slot: long enough for the sibling's whole build to end before it does.
const groupFrameProviderBuildWindow = 1500 * time.Millisecond

// TestExecutionGroupMemberVersionFrameAfterASiblingBuildWithholdsNothing: `a`
// and `b` share a fixed version group, `a` picks up `p`'s version and has a
// fix of its own, so `a`'s version frame waits for `p`'s record while `b`,
// which reads `a`'s folder only as a member of its group, builds and
// publishes. `a`'s version frame then writes its own folder after `b`'s build
// read it: that write is `a`'s own, so neither `b`'s check nor the check after
// `a`'s frame withholds anything, and the group releases on one version.
func TestExecutionGroupMemberVersionFrameAfterASiblingBuildWithholdsNothing(t *testing.T) {
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	mark := func(label string, sleep time.Duration) string { return repo.TsmarkScript("timeline.log", label, sleep) }
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{
		"p-build": {executionRecordingScript, mark("$DISPAT_PACKAGE-build", groupFrameProviderBuildWindow)},
		"build":   {executionRecordingScript, mark("$DISPAT_PACKAGE-build", 0)},
		"publish": {mark("$DISPAT_PACKAGE-publish", 0)},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"core": {Path: models.PathList{"packages/core"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			Flow: &models.SpaceFlowConfig{Build: []string{"p-build"}, Publish: []string{"publish"}}},
		"apps": {Path: models.PathList{"packages/apps"}, Versioning: models.VersioningFixed,
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow:        &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "a", Provider: "p"}}
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv: executionSecretEnv,
		Workers:   []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:  &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.WriteConfigModel(cfg)
	repo.WriteFile("packages/core/p/package.json", `{"name": "@acme/p", "version": "1.0.0"}`)
	repo.WriteFile("packages/apps/a/package.json",
		`{"name": "@acme/a", "version": "1.0.0", "dependencies": {"@acme/p": "workspace:*"}}`)
	repo.WriteFile("packages/apps/b/package.json", `{"name": "@acme/b", "version": "1.0.0"}`)
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"p", "a", "b"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	repo.WriteFile("packages/apps/a/own.txt", "own\n")
	repo.Commit("fix(a): a change of its own")
	repo.WriteFile("packages/core/p/change.txt", "change\n")
	repo.Commit("feat(p)^: the group follows its provider")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 2)

	res := rig.release()

	stopAll(t, workers)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
		"a group member's own version frame changes nothing its sibling was built from\nstdout:\n%s", res.Stdout)
	tl := repo.Timeline("timeline.log")
	harness.AssertSequential(t, harness.Find(t, tl, "b-build"), harness.Find(t, tl, "p-publish"))
	for _, tag := range []string{"p@1.1.0", "a@1.0.1", "b@1.0.1"} {
		assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
	}
	manifest, err := os.ReadFile(repo.Path("packages", "apps", "a", "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(manifest), `"version": "1.0.1"`, "a's frame wrote the group's version")
}
