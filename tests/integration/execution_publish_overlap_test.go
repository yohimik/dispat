// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, overlapping publications: with execution.overlapPublications the
// orchestrator lets the publication commands of one repository run at once,
// while every hook, every installation and every record of that repository
// stays serial and every command still follows its own revalidation (§28.6).

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	publishOverlapInputChangedCode = "E234"
	publishOverlapRecordWindow     = 300 * time.Millisecond
	publishOverlapHookWindow       = 500 * time.Millisecond
	publishOverlapCommandWindow    = 300 * time.Millisecond
	publishOverlapCapacity         = 2
)

// publishOverlapRendezvous makes ui's and docs' publication commands wait for
// each other inside the command, so the scenario fails (exit 7, after 30 s)
// unless the two commands of one repository really run at once.
func publishOverlapRendezvous(gate string) string {
	return `case "$DISPAT_PACKAGE" in ui) other=docs ;; docs) other=ui ;; *) other= ;; esac
if [ -n "$other" ]; then
  touch ` + harness.ShQuote(gate) + `/"$DISPAT_PACKAGE".started
  i=0; while [ ! -f ` + harness.ShQuote(gate) + `/"$other".started ]; do
    [ $i -lt 600 ] || exit 7; sleep 0.05; i=$((i+1)); done
fi`
}

// newPublishOverlapRig is the §28.7 workspace with nothing to install before a
// publication: no declared build outputs and no space-wide beforePublish hook.
// Builds run on the choreographers and publications on an orchestrator that
// takes two tasks at once, with execution.overlapPublications on. ui and docs
// both consume only assets, so their publications are the ones that may
// overlap. publish is the publish command; the postPublish hook marks each
// package's exclusive tail in records.log.
func newPublishOverlapRig(t *testing.T, publish func(*harness.Repo) string,
	adjust ...func(*models.File)) *executionRig {
	t.Helper()
	var timed *harness.Repo
	return newExecutionWorkspace(t, func(repo *harness.Repo) string {
		timed = repo
		return executionRecordingScript
	}, append([]func(*models.File){func(cfg *models.File) {
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Execution.Concurrency = models.Int(publishOverlapCapacity)
		cfg.Execution.OverlapPublications = true
		cfg.Scripts["publish"] = models.Script{publish(timed)}
		cfg.Scripts["postpublish"] = models.Script{
			timed.TsmarkScript("records.log", "$DISPAT_PACKAGE", publishOverlapRecordWindow)}
		space := cfg.Spaces["libs"]
		space.Flow.PostPublish = []string{"postpublish"}
		cfg.Spaces["libs"] = space
	}}, adjust...)...)
}

// timedPublish wraps a publication command in a publications.log interval.
func timedPublish(repo *harness.Repo, command string) string {
	return repo.TsmarkCommandScript(harness.TsmarkCommandOptions{LogFile: "publications.log",
		Label: "$DISPAT_PACKAGE", Sleep: publishOverlapCommandWindow, Command: command})
}

// assertNoOverlapWithOthers asserts that no interval of exclusive overlaps an
// interval of commands labelled with another package.
func assertNoOverlapWithOthers(t *testing.T, exclusive, commands []harness.Interval) {
	t.Helper()
	for _, held := range exclusive {
		for _, command := range commands {
			if held.Label == command.Label {
				continue
			}
			assert.Falsef(t, held.Start.Before(command.End) && command.Start.Before(held.End),
				"%s's exclusive span [%s .. %s] overlapped %s's publication command [%s .. %s]",
				held.Label, held.Start.Format(time.RFC3339Nano), held.End.Format(time.RFC3339Nano),
				command.Label, command.Start.Format(time.RFC3339Nano), command.End.Format(time.RFC3339Nano))
		}
	}
}

// TestExecutionPublicationCommandsOverlapWhileRecordsSerializePerOwner: ui's
// and docs' commands run at once on the orchestrator, every package is
// recorded, and the exclusive tails (record and postPublish) run one at a
// time and beside no command of the repository.
// It runs in every distribution mode: an interpreting node compiles the
// graph itself, from the pinned invocation, and must sign the same one.
func TestExecutionPublicationCommandsOverlapWhileRecordsSerializePerOwner(t *testing.T) {
	for _, mode := range []string{"compilation", "interpretation", "hybrid"} {
		t.Run(mode, func(t *testing.T) {
			assertPublicationCommandsOverlap(t, mode)
		})
	}
}

func assertPublicationCommandsOverlap(t *testing.T, mode string) {
	gate := t.TempDir()
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, publishOverlapRendezvous(gate))
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.repo.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL,
		"--distribution-mode", mode)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	publications := rig.repo.Timeline("publications.log")
	require.Len(t, publications, len(executionWorkspacePackages), "every package published")
	harness.AssertOverlaps(t, harness.Find(t, publications, "ui"), harness.Find(t, publications, "docs"))
	records := rig.repo.Timeline("records.log")
	require.Len(t, records, len(executionWorkspacePackages), "every package reached its tail")
	harness.AssertConcurrencyBudget(t, records, 1)
	assertNoOverlapWithOthers(t, records, publications)
	for _, name := range executionWorkspacePackages {
		assert.True(t, rig.repo.IsTagged(name+"@0.1.0"), "%s is recorded", name)
	}
	harness.AssertSequential(t, harness.Find(t, records, "ui"), harness.Find(t, publications, "app"))
	harness.AssertSequential(t, harness.Find(t, records, "docs"), harness.Find(t, publications, "app"))
	stopAll(t, workers)
}

// TestExecutionPublishHookExcludesOwnerPublicationCommands: docs alone has a
// beforePublish hook. The hook writes the checkout, so it never runs while a
// publication command of the repository runs, whichever package's.
func TestExecutionPublishHookExcludesOwnerPublicationCommands(t *testing.T) {
	var hooks *harness.Repo
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		hooks = repo
		return timedPublish(repo, "sleep 1")
	}, func(cfg *models.File) {
		cfg.Scripts["prepublish"] = models.Script{
			hooks.TsmarkScript("hooks.log", "$DISPAT_PACKAGE", publishOverlapHookWindow)}
		cfg.Packages = map[string]models.PackageConfig{
			"docs": {Flow: &models.SpaceFlowConfig{BeforePublish: []string{"prepublish"}}},
			"ui":   {Flow: &models.SpaceFlowConfig{BeforePublish: []string{"prepublish"}}},
		}
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	publications := rig.repo.Timeline("publications.log")
	require.Len(t, publications, len(executionWorkspacePackages))
	hookRuns := rig.repo.Timeline("hooks.log")
	require.Len(t, hookRuns, 2, "the two packages that state the hook ran it")
	assertNoOverlapWithOthers(t, hookRuns, publications)
	assertNoOverlapWithOthers(t, rig.repo.Timeline("records.log"), publications)
	for _, name := range []string{"ui", "docs"} {
		harness.AssertSequential(t, harness.Find(t, hookRuns, name), harness.Find(t, publications, name))
	}
	stopAll(t, workers)
}

// TestExecutionPublicationCommandChangingAnotherPackageInputIsReported (vector
// 19a): docs' publication command writes into assets, a provider ui was built
// against, while ui's command runs. Both commands ran, so both packages are
// recorded; ui reports the changed input under E234 and the run fails.
func TestExecutionPublicationCommandChangingAnotherPackageInputIsReported(t *testing.T) {
	gate := t.TempDir()
	quoted := harness.ShQuote(gate)
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, `case "$DISPAT_PACKAGE" in
  ui) touch `+quoted+`/ui.started
      i=0; while [ ! -f `+quoted+`/docs.wrote ]; do [ $i -lt 600 ] || exit 7; sleep 0.05; i=$((i+1)); done ;;
  docs) i=0; while [ ! -f `+quoted+`/ui.started ]; do [ $i -lt 600 ] || exit 7; sleep 0.05; i=$((i+1)); done
      printf 'written by docs publish\n' >> ../assets/main.txt
      touch `+quoted+`/docs.wrote ;;
esac`)
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	events := executionEvents(res)
	assert.True(t, harness.IsCodePresentForPackage(events, publishOverlapInputChangedCode, "ui"),
		"ui reports the input another command changed\nstdout:\n%s", res.Stdout)
	for _, name := range []string{"assets", "ui", "docs"} {
		assert.True(t, rig.repo.IsTagged(name+"@0.1.0"), "%s published and no record is withheld", name)
	}
	assert.False(t, rig.repo.IsTagged("app@0.1.0"), "app was built against the assets that changed")
	stopAll(t, workers)
}

// TestExecutionLockLossDuringOverlappedPublicationsStartsNoNewCommand: the
// release lock disappears while ui's and docs' commands both run. Both are
// recorded, since a record of a completed effect is not a new effect, and the
// next publication, app's, never starts.
func TestExecutionLockLossDuringOverlappedPublicationsStartsNoNewCommand(t *testing.T) {
	gate := t.TempDir()
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, publishOverlapRendezvous(gate)+`
if [ "$DISPAT_PACKAGE" = ui ]; then git -C "$DISPAT_IT_EXECUTION_ORIGIN" tag -d dispat-release-lock; fi`)
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release("DISPAT_IT_EXECUTION_ORIGIN=" + rig.origin)

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.True(t, harness.IsCodePresent(executionEvents(res), executionLockCode),
		"the run reports the lock it no longer holds\nstdout:\n%s", res.Stdout)
	publications := rig.repo.Timeline("publications.log")
	for _, name := range []string{"ui", "docs"} {
		harness.Find(t, publications, name)
		assert.True(t, rig.repo.IsTagged(name+"@0.1.0"), "%s's completed publication is recorded", name)
	}
	for _, publication := range publications {
		assert.NotEqual(t, "app", publication.Label, "no publication starts after the lock is gone")
	}
	assert.False(t, rig.repo.IsTagged("app@0.1.0"))
	assert.False(t, remoteHoldsLock(t, rig.origin), "the lock this run lost is not re-created by it")
	stopAll(t, workers)
}

// TestExecutionUncertainPublicationAmongOverlappedRetainsLock: ui's command
// ends without a verified destination outcome (E228) after docs' command,
// which overlapped it, succeeded. The run keeps the release lock, docs is
// recorded and reported published, and app never publishes.
func TestExecutionUncertainPublicationAmongOverlappedRetainsLock(t *testing.T) {
	gate := t.TempDir()
	quoted := harness.ShQuote(gate)
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, publishOverlapRendezvous(gate)+`
case "$DISPAT_PACKAGE" in
  docs) touch `+quoted+`/docs.done ;;
  ui) i=0; while [ ! -f `+quoted+`/docs.done ]; do [ $i -lt 600 ] || exit 8; sleep 0.05; i=$((i+1)); done
      sleep 0.5; exit 7 ;;
esac`)
	}, func(cfg *models.File) {
		cfg.Scripts["verify"] = models.Script{"exit 3"}
		cfg.Publish = &models.PublishConfig{AdoptPublished: &models.AdoptPublishedConfig{Verify: []string{"verify"}}}
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Contains(t, res.Stdout+res.Stderr, executionPublicationUnknownCode)
	assert.True(t, remoteHoldsLock(t, rig.origin), "the uncertain publication retains release exclusion")
	assert.True(t, rig.repo.IsTagged("docs@0.1.0"), "the sibling that succeeded is recorded")
	assert.False(t, rig.repo.IsTagged("ui@0.1.0"))
	assert.False(t, rig.repo.IsTagged("app@0.1.0"))
	for _, event := range executionEvents(res) {
		if event.Package() == "docs" {
			assert.NotEqual(t, "failed", event.Str("status"), "docs is never reported unpublished: %v", event)
		}
	}
	publications := rig.repo.Timeline("publications.log")
	for _, publication := range publications {
		assert.NotEqual(t, "app", publication.Label, "nothing publishes after the uncertain outcome")
	}
	stopAll(t, workers)
}

// TestExecutionChangedProviderWithholdsDependentPublicationsWithOverlap is
// the changed-provider scenario with execution.overlapPublications on: the
// overlap changes nothing about which publications the revalidation
// withholds.
func TestExecutionChangedProviderWithholdsDependentPublicationsWithOverlap(t *testing.T) {
	runChangedProviderWithholdsDependentPublications(t, executionPublicationsOverlapping, func(cfg *models.File) {
		cfg.Execution.Concurrency = models.Int(publishOverlapCapacity)
		cfg.Execution.OverlapPublications = true
	})
}

// TestExecutionUncertainPublicationLetsTheOverlappingCommandInFlightFinish:
// ui's command ends without a verified outcome while docs' overlapping
// command is still running. ui's decision waits for the lane, so docs'
// command is not interrupted by the stop that decision causes: it finishes
// and is recorded, and the lock stays held for ui.
func TestExecutionUncertainPublicationLetsTheOverlappingCommandInFlightFinish(t *testing.T) {
	gate := t.TempDir()
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, publishOverlapRendezvous(gate)+`
case "$DISPAT_PACKAGE" in
  docs) sleep 2 ;;
  ui) exit 7 ;;
esac`)
	}, func(cfg *models.File) {
		cfg.Scripts["verify"] = models.Script{"exit 3"}
		cfg.Publish = &models.PublishConfig{AdoptPublished: &models.AdoptPublishedConfig{Verify: []string{"verify"}}}
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.NotZero(t, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Contains(t, res.Stdout+res.Stderr, executionPublicationUnknownCode)
	assert.True(t, remoteHoldsLock(t, rig.origin), "the uncertain publication retains release exclusion")
	publications := rig.repo.Timeline("publications.log")
	ui, docs := harness.Find(t, publications, "ui"), harness.Find(t, publications, "docs")
	require.True(t, ui.End.Before(docs.End), "ui's command ended while docs' still ran")
	assert.True(t, rig.repo.IsTagged("docs@0.1.0"), "the command in flight finished and is recorded")
	assert.False(t, rig.repo.IsTagged("ui@0.1.0"))
	stopAll(t, workers)
}
