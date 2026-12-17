// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, overlapping publications: with execution.overlapPublications the
// orchestrator lets the publication commands of one repository run at once,
// while every hook, every installation and every record of that repository
// stays serial and every command still follows its own revalidation (§28.6).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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
// recorded; ui reports the changed input under E234 and the run fails. app
// was built against assets too: docs' command writes only once app's build
// has ended, so app's own check finds the change and app is withheld.
func TestExecutionPublicationCommandChangingAnotherPackageInputIsReported(t *testing.T) {
	gate := t.TempDir()
	quoted := harness.ShQuote(gate)
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, `case "$DISPAT_PACKAGE" in
  ui) touch `+quoted+`/ui.started
      `+lockLossWait("[ -f "+quoted+"/docs.wrote ]")+` ;;
  docs) `+lockLossWait("[ -f "+quoted+"/ui.started ] && [ -f "+quoted+"/app.built ]")+`
      printf 'written by docs publish\n' >> ../assets/main.txt
      touch `+quoted+`/docs.wrote ;;
esac`)
	}, func(cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionRecordingScript + `
if [ "$DISPAT_PACKAGE" = app ]; then touch ` + quoted + `/app.built; fi`}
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

// siblingFolderWriteScript is ui's publication command in the scenario of
// TestExecutionPublicationCheckLeavesARunningSiblingFolderToItsCommand: it
// writes a file into its own folder, signals that, and runs on until docs'
// command has started (bounded). docs only marks that its command started.
func siblingFolderWriteScript(gate string) string {
	quoted := harness.ShQuote(gate)
	return `case "$DISPAT_PACKAGE" in
  ui) printf 'written by ui publish\n' > published-by-ui.txt
      touch ` + quoted + `/ui.wrote
      i=0; while [ ! -f ` + quoted + `/docs.started ] && [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done ;;
  docs) touch ` + quoted + `/docs.started ;;
esac`
}

// TestExecutionPublicationCheckLeavesARunningSiblingFolderToItsCommand: ui
// and docs share one version, so each one's folder is a relevant input of the
// other. docs' build ends only once ui's publication command has written into
// ui's folder, so docs' revalidation runs while that command still writes
// there. What a running command of the owner writes in its own folder is no
// change to docs' inputs (§28.6): docs is not withheld, its command overlaps
// ui's, and every package is recorded.
func TestExecutionPublicationCheckLeavesARunningSiblingFolderToItsCommand(t *testing.T) {
	gate := t.TempDir()
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, siblingFolderWriteScript(gate))
	}, func(cfg *models.File) {
		space := cfg.Spaces["libs"]
		space.Versioning = models.VersioningFixed
		cfg.Spaces["libs"] = space
		cfg.Scripts["build"] = models.Script{executionRecordingScript + `
if [ "$DISPAT_PACKAGE" = docs ]; then ` + lockLossWait("[ -f "+harness.ShQuote(gate)+"/ui.wrote ]") + `; fi`}
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	events := executionEvents(res)
	assert.False(t, harness.IsCodePresentForPackage(events, executionIntegrityCode, "docs"),
		"docs is not withheld for what ui's running command writes in ui's folder\nstdout:\n%s", res.Stdout)
	publications := rig.repo.Timeline("publications.log")
	harness.AssertOverlaps(t, harness.Find(t, publications, "ui"), harness.Find(t, publications, "docs"))
	for _, name := range executionWorkspacePackages {
		assert.True(t, rig.repo.IsTagged(name+"@0.1.0"), "%s is recorded", name)
	}
	stopAll(t, workers)
}

// The orders in which an overlapped run can notice that ui's command took the
// release lock away. Each is forced by rendezvous files, because which order a
// loaded machine happens to take decides which outcome is right.
const (
	// lockLossWhileBothRun: the loss is noticed while ui's and docs' commands
	// both still run.
	lockLossWhileBothRun = "noticed while both commands run"
	// lockLossWhileSiblingRuns: ui's command has ended and docs' still runs.
	lockLossWhileSiblingRuns = "noticed while the sibling's command runs"
	// lockLossAfterBothEnded: neither command runs any more.
	lockLossAfterBothEnded = "noticed after both commands ended"
	// lockLossWaitTicksCount bounds every wait of the scenario's scripts, in
	// 50 ms ticks, so a wait that is never satisfied fails the run instead of
	// hanging it.
	lockLossWaitTicksCount = 1200
	// lockLossUnreachedExitCode is the exit status of a scripted wait that ran
	// out, which no outcome this test accepts can contain.
	lockLossUnreachedExitCode = 9
	// lockLossWorkerStopGrace is how long an interrupted node is given to end
	// its Git commands before it is killed.
	lockLossWorkerStopGrace = 2 * time.Second
	// lockLossWorkerExitWait bounds the wait for a killed node's exit.
	lockLossWorkerExitWait = 5 * time.Second
)

// lockLossWait is a bounded shell wait for condition, a test command.
func lockLossWait(condition string) string {
	return fmt.Sprintf(`i=0; until %s; do [ $i -lt %d ] || exit %d; sleep 0.05; i=$((i+1)); done`,
		condition, lockLossWaitTicksCount, lockLossUnreachedExitCode)
}

// lockLossScenario is one order: the condition app's build waits for before it
// ends (its result makes the run verify its lock, which is how the loss is
// noticed while publication commands run), what ui's and docs'
// commands do after ui removed the lock, and which publications end recorded
// rather than halted.
type lockLossScenario struct {
	notice   string
	ui, docs string
	recorded []string
	halted   []string
}

// lockLossScenarios builds the three orders over the rendezvous folder gate
// and the publications log.
func lockLossScenarios(gate, publications string) map[string]lockLossScenario {
	quotedGate, quotedLog := harness.ShQuote(gate), harness.ShQuote(publications)
	never := lockLossWait("[ -f " + quotedGate + "/never ]")
	uiEnded := "grep -q '^ui end ' " + quotedLog
	docsEnded := "grep -q '^docs end ' " + quotedLog
	return map[string]lockLossScenario{
		lockLossWhileBothRun: {notice: "[ -f " + quotedGate + "/deleted ]", ui: never, docs: never,
			halted: []string{"ui", "docs"}},
		lockLossWhileSiblingRuns: {notice: "[ -f " + quotedGate + "/notice ]", ui: "true",
			docs:     lockLossWait(uiEnded) + "; touch " + quotedGate + "/notice; " + never,
			recorded: []string{"ui"}, halted: []string{"docs"}},
		lockLossAfterBothEnded: {notice: uiEnded + " && " + docsEnded, ui: "true", docs: "true",
			recorded: []string{"ui", "docs"}},
	}
}

// TestExecutionLockLossDuringOverlappedPublicationsStartsNoNewCommand: ui's
// command removes the release lock while ui's and docs' commands overlap, and
// app's build, delegated and in flight, makes the run notice the loss at a
// chosen moment. Whatever the order, app's publication never starts, the run
// reports the lost lock and exits 1, and the lock is not re-created. A command
// that had ended is a completed effect and is recorded, since a record of an
// effect is not a new effect. A command still running is halted with the run,
// so its outcome is unknown: it is reported uncertain (E228), never recorded
// and never reported published or failed.
func TestExecutionLockLossDuringOverlappedPublicationsStartsNoNewCommand(t *testing.T) {
	for _, order := range []string{lockLossWhileBothRun, lockLossWhileSiblingRuns, lockLossAfterBothEnded} {
		t.Run(order, func(t *testing.T) {
			assertOverlappedLockLoss(t, order)
		})
	}
}

func assertOverlappedLockLoss(t *testing.T, order string) {
	t.Helper()
	gate := t.TempDir()
	quotedGate := harness.ShQuote(gate)
	var scenario lockLossScenario
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		scenario = lockLossScenarios(gate, repo.Path("publications.log"))[order]
		return timedPublish(repo, publishOverlapRendezvous(gate)+`
case "$DISPAT_PACKAGE" in
  ui) `+lockLossWait("[ -f "+quotedGate+"/app.building ]")+`
      git -C "$DISPAT_IT_EXECUTION_ORIGIN" tag -d dispat-release-lock && touch `+quotedGate+`/deleted
      `+scenario.ui+` ;;
  docs) `+scenario.docs+` ;;
esac`)
	}, func(cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionRecordingScript + `
if [ "$DISPAT_PACKAGE" = app ]; then touch ` + quotedGate + `/app.building; ` + lockLossWait(scenario.notice) + `; fi`}
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release("DISPAT_IT_EXECUTION_ORIGIN=" + rig.origin)

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	events := executionEvents(res)
	assert.True(t, harness.IsCodePresent(events, executionLockCode),
		"the run reports the lock it no longer holds\nstdout:\n%s", res.Stdout)
	marks := publicationMarks(t, rig.repo.Path("publications.log"))
	for _, name := range scenario.recorded {
		assert.Equal(t, []string{"start", "end"}, marks[name], "%s's command ran to its end", name)
		assert.True(t, rig.repo.IsTagged(name+"@0.1.0"), "%s's completed publication is recorded", name)
		assert.True(t, isReportedPublished(events, name), "%s is reported published\nstdout:\n%s", name, res.Stdout)
	}
	for _, name := range scenario.halted {
		assert.Equal(t, []string{"start"}, marks[name], "%s's command was halted with the run", name)
		assert.Contains(t, res.Stdout, "publication of "+name+"@0.1.0 may still be in flight",
			"%s's interrupted publication is reported uncertain", name)
		assert.False(t, rig.repo.IsTagged(name+"@0.1.0"), "%s's uncertain publication has no record", name)
		assert.False(t, isReportedPublished(events, name), "%s is never reported published", name)
		for _, event := range events {
			if event.Package() == name {
				assert.NotEqual(t, "failed", event.Str("status"), "%s is never reported unpublished: %v", name, event)
			}
		}
	}
	assert.False(t, harness.IsCodePresent(events, publishOverlapInputChangedCode),
		"a halted sibling is no input change of the publication that completed\nstdout:\n%s", res.Stdout)
	assert.NotContains(t, marks, "app", "no publication starts after the lock is gone")
	assert.False(t, rig.repo.IsTagged("app@0.1.0"))
	assert.False(t, remoteHoldsLock(t, rig.origin), "the lock this run lost is not re-created by it")
	// The node that ran app's build holds a claim the lost lock can never
	// settle, and would wait out its report timeout for that settlement; how
	// it ends is not what this test is about. It is interrupted first, so the
	// Git commands it runs in its folders have ended before it is killed and
	// those folders are removed.
	for _, worker := range workers {
		worker.proc.Signal(syscall.SIGINT)
	}
	time.Sleep(lockLossWorkerStopGrace)
	for _, worker := range workers {
		worker.proc.KillForDiagnostic(lockLossWorkerExitWait)
	}
}

// publicationMarks reads the publications log by label, keeping a start with
// no end: a halted command never writes its end mark.
func publicationMarks(t *testing.T, path string) map[string][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	marks := make(map[string][]string)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		require.Lenf(t, fields, 3, "malformed timeline line %q", line)
		marks[fields[0]] = append(marks[fields[0]], fields[1])
	}
	return marks
}

// isReportedPublished reports whether the run said name was published.
func isReportedPublished(events []harness.Event, name string) bool {
	for _, event := range events {
		if event.Package() == name && event.Str("message") == "published" {
			return true
		}
	}
	return false
}

// TestExecutionLockRemovedByBeforePublishWithholdsTheCommandWithOverlap: docs
// alone has a beforePublish hook, and the hook removes the release lock. The
// check that follows the hook, before the command, finds the lock gone: docs'
// command never starts and nothing records docs, the run reports E336 and
// exits 1, and app's publication never starts. With the setting on, the hook
// holds the repository's lane alone and the command would follow it at once,
// so this check, and no later one, is what keeps the command from starting.
func TestExecutionLockRemovedByBeforePublishWithholdsTheCommandWithOverlap(t *testing.T) {
	rig := newPublishOverlapRig(t, func(repo *harness.Repo) string {
		return timedPublish(repo, "true")
	}, func(cfg *models.File) {
		cfg.Scripts["droplock"] = models.Script{`git -C "$DISPAT_IT_EXECUTION_ORIGIN" tag -d dispat-release-lock`}
		cfg.Packages = map[string]models.PackageConfig{
			"docs": {Flow: &models.SpaceFlowConfig{BeforePublish: []string{"droplock"}}},
		}
	})
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release("DISPAT_IT_EXECUTION_ORIGIN=" + rig.origin)

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	events := executionEvents(res)
	assert.True(t, harness.IsCodePresent(events, executionLockCode),
		"the run reports the lock it no longer holds\nstdout:\n%s", res.Stdout)
	marks := publicationMarks(t, rig.repo.Path("publications.log"))
	assert.NotContains(t, marks, "docs", "docs' command never starts after its hook removed the lock")
	assert.False(t, rig.repo.IsTagged("docs@0.1.0"), "nothing records a publication that never started")
	assert.False(t, isReportedPublished(events, "docs"))
	assert.NotContains(t, res.Stdout, "publication of docs@0.1.0 may still be in flight",
		"a command that never started leaves no uncertain publication")
	assert.NotContains(t, marks, "app", "no publication starts after the lock is gone")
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

// groupFrameOverlapFirstNodeCapacity is the first node's slots in
// TestExecutionGroupMemberFrameDuringAnOverlappedCommandIsItsOwn: two
// overlapping publication commands, `a`'s beforeAll hook and `a`'s version
// frame each hold one.
const groupFrameOverlapFirstNodeCapacity = 4

// TestExecutionGroupMemberFrameDuringAnOverlappedCommandIsItsOwn: vector 19g
// with the overlap forced. `a` and `b` share a fixed version group. `b`'s
// publication command waits until `a`'s version frame has written `a`'s
// folder, which `a`'s beforeAll hook holds back until `d`'s command has seen
// `b`'s start, and `d`'s command waits for `b`'s to end, so the two commands
// overlap and `a`'s frame writes `a`'s folder while `b`'s command runs; `a`'s
// own publication starts only once no command runs, so its folder is among
// what the revalidation after `b`'s command compares. That write is `a`'s
// own: neither that revalidation nor any other check reports it, and every
// package is recorded. When `d`'s command also writes a file into `a`'s
// folder before `a` is versioned and built, that write alone is reported
// against `b` (E234) by the revalidation after `b`'s command, not by the check
// after `a`'s frame, which would fail `a`: every package is recorded and the
// run fails.
func TestExecutionGroupMemberFrameDuringAnOverlappedCommandIsItsOwn(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		isStrayed bool
	}{{name: "the frame's own write"}, {name: "and a write by another command", isStrayed: true}} {
		t.Run(scenario.name, func(t *testing.T) {
			runGroupFrameDuringOverlappedCommand(t, scenario.isStrayed)
		})
	}
}

// runGroupFrameDuringOverlappedCommand is one case of
// TestExecutionGroupMemberFrameDuringAnOverlappedCommandIsItsOwn.
func runGroupFrameDuringOverlappedCommand(t *testing.T, isStrayed bool) {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	gate := t.TempDir()
	started := harness.ShQuote(filepath.Join(gate, "b.publishing"))
	ended := harness.ShQuote(filepath.Join(gate, "b.done"))
	strayed := harness.ShQuote(filepath.Join(gate, "d.strayed"))
	versioned := `grep -q '"version": "1.0.1"' ` + harness.ShQuote(repo.Path("packages", "apps", "a", "package.json"))
	stray := "true"
	if isStrayed {
		stray = `printf 'stray\n' > ` + harness.ShQuote(repo.Path("packages", "apps", "a", "stray.txt"))
	}
	cfg := harness.BaseFile(4, 4)
	cfg.Scripts = map[string]models.Script{
		"build":     {executionRecordingScript},
		"beforeall": {`[ "$DISPAT_PACKAGE" != a ] || { ` + lockLossWait("[ -f "+strayed+" ]") + `; }`},
		"publish": {`case "$DISPAT_PACKAGE" in
b) touch ` + started + ` && ` + lockLossWait(versioned) + ` && sleep 0.3 && touch ` + ended + ` ;;
d) ` + lockLossWait("[ -f "+started+" ]") + ` && ` + stray + ` && touch ` + strayed + ` && ` +
			lockLossWait("[ -f "+ended+" ]") + ` ;;
esac`},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"apps": {Path: models.PathList{"packages/apps"}, Versioning: models.VersioningFixed,
			AutoVersion: &models.AutoVersionConfig{Match: []string{"workspace:*"}},
			Flow: &models.SpaceFlowConfig{BeforeAll: []string{"beforeall"}, Build: []string{"build"},
				Publish: []string{"publish"}}},
		"solo": {Path: models.PathList{"packages/solo"},
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, Publish: []string{"publish"}}},
	}
	// a's prepublication hook makes a's publication start only while no
	// publication command runs, so a's command never overlaps b's and a's
	// folder stays among what b's revalidation after its command compares.
	cfg.Scripts["hold"] = models.Script{"true"}
	cfg.Packages = map[string]models.PackageConfig{
		"a": {Flow: &models.SpaceFlowConfig{BeforePublish: []string{"hold"}}},
	}
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv:           executionSecretEnv,
		Concurrency:         models.Int(groupFrameOverlapFirstNodeCapacity),
		OverlapPublications: true,
		Workers:             []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:            &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.WriteConfigModel(cfg)
	for _, name := range []string{"a", "b"} {
		repo.WriteFile("packages/apps/"+name+"/package.json", `{"name": "@acme/`+name+`", "version": "1.0.0"}`)
	}
	repo.WriteFile("packages/solo/d/package.json", `{"name": "@acme/d", "version": "1.0.0"}`)
	repo.Commit("chore: lay out the workspace")
	for _, name := range []string{"a", "b", "d"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	repo.WriteFile("packages/apps/a/own.txt", "own\n")
	repo.WriteFile("packages/solo/d/own.txt", "own\n")
	repo.Commit("fix(a,d): changes of their own")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 2)

	res := rig.release()

	stopAll(t, workers)
	for _, tag := range []string{"a@1.0.1", "b@1.0.1", "d@1.0.1"} {
		assert.True(t, repo.IsTagged(tag), "tags: %v", repo.TagList())
	}
	assert.False(t, harness.IsCodePresent(executionEvents(res), executionIntegrityCode),
		"nothing is withheld, and a's frame is not failed for b, whose command runs\nstdout:\n%s", res.Stdout)
	if isStrayed {
		require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.True(t, harness.IsCodePresentForPackage(executionEvents(res), publishOverlapInputChangedCode, "b"),
			"another command's write into a's folder is reported\nstdout:\n%s", res.Stdout)
		assert.Contains(t, res.Stdout, "overlapped the publication commands of d (packages/apps/a/stray.txt)",
			"and it alone, not a's own frame write")
		return
	}
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.False(t, harness.IsCodePresent(executionEvents(res), publishOverlapInputChangedCode),
		"a's own frame write is no change to b's inputs\nstdout:\n%s", res.Stdout)
}
