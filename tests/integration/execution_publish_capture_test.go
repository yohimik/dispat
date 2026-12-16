// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distributed execution: a build dispatched while a provider's
// publication command writes a file of its own in its folder is built from
// that folder as the publication's check accepted it, and what the command
// writes there, whether it removes the file again or leaves it, is the
// publication's own output rather than a change to the consumer's inputs.

import (
	"testing"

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
// runs. app is built from assets' folder as assets' check accepted it, and
// app's own check reads the file the command removed again, or left behind,
// as assets' output: nobody is withheld and every package is recorded, with
// execution.overlapPublications off and on.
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
				if scenario.isOverlap {
					cfg.Execution.Concurrency = models.Int(publishOverlapCapacity)
					cfg.Execution.OverlapPublications = true
				}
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
