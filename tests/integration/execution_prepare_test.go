// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, fourth part: the build dependencies a run does not release, the
// edges the release rules do not propagate along, and the edge that says a
// consumer still waits for its provider's registry (CCME §28.5).
//
// The fixture is the previous one with a history behind it. Every package is
// tagged at the bootstrap commit, so a scenario decides which of them this run
// releases simply by committing against them: a consumer that changed is a
// consumer whose provider has not, which is the whole situation §28.5 is
// about. `assets` still builds a `dist` its consumers refuse to build without,
// so "the bytes reached the consumer" is something the run either did or
// failed on rather than something a log claims.
//
// What must not happen is asserted as hard as what must. A prepared provider
// is a package that produced bytes and released nothing, so the scenarios read
// the tags, the changelog files and the delivered events, and each of the
// three has to say that `assets` is exactly where it was.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// executionPreparePackages is the fixture's shape: `assets` is consumed by
// `ui` and `docs`, and `solo` is consumed by nobody, which is what makes
// "an unrelated package released anyway" a claim this fixture can carry.
var executionPreparePackages = []string{"assets", "docs", "solo", "ui"}

const executionPreparedProviderSettlementWait = 60 * time.Second
const executionFailedPreparedProviderAdmissionSeconds = 5
const executionPreparedProviderWorkerDiagnosticWait = 5 * time.Second

// executionPrepareBaseline is the version every package is tagged at before a
// scenario commits anything, which is what lets one commit decide what this
// run releases.
const executionPrepareBaseline = "1.0.0"

// executionPrepareKind is the word a preparation travels under, in the task
// name, in the assignment and in the branch label.
const executionPrepareKind = "prepare"

// executionPrepareBuild is the build script of this fixture: every package
// records where it ran and writes a `dist`, and the consumers of `assets`
// refuse to build without the exact bytes it wrote.
const executionPrepareBuild = executionRecordingScript + " &&\n" + executionPrepareBuildBody

// executionPrepareFailingBuild is the same script with the provider's build
// failing after it has recorded itself, which is what makes "it was built once
// and not again" a claim the fixture can carry about a failure.
const executionPrepareFailingBuild = executionRecordingScript + ` &&
{ [ "$DISPAT_PACKAGE" != assets ] || exit 3; } &&
` + executionPrepareBuildBody

// executionPrepareBuildBody is what a build of this fixture does once it has
// recorded that it ran.
const executionPrepareBuildBody = `mkdir -p dist &&
case "$DISPAT_PACKAGE" in
  assets)
    printf 'assets %s %s\n' "$DISPAT_NEW_VERSION" "${DISPAT_EXECUTION_NODE:-orchestrator}" > dist/bundle.js ;;
  solo)
    printf 'solo %s\n' "$DISPAT_NEW_VERSION" > dist/solo.txt ;;
  *)
    test -f ../assets/dist/bundle.js &&
    cp ../assets/dist/bundle.js dist/from-assets.txt ;;
esac &&
printf '%s %s %s\n' probe-inputs "$DISPAT_PACKAGE" \
  "$(cat dist/* | tr ' ' '_' | tr '\n' '+')" >> "$DISPAT_IT_EXECUTION_LOG"`

// newExecutionPrepareWorkspace seeds the fixture and tags every package at the
// bootstrap commit, so that a scenario's own commits are the only pending work
// in the repository.
//
// The adjustment is handed the repository as well as the configuration,
// because half of these scenarios need a script whose path only exists once
// the repository does: a timing mark, a file a build waits on.
func newExecutionPrepareWorkspace(t *testing.T,
	adjust ...func(*harness.Repo, *models.File)) *executionRig {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := harness.BaseFile(4, 4)
	cfg.BuildOutputs = []string{"dist"}
	cfg.Scripts = map[string]models.Script{
		"build": {executionPrepareBuild}, "publish": {"echo publishing"},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages"}, Flow: buildPublish()},
	}
	cfg.Dependencies = []models.DependencyConfig{
		{Consumer: "ui", Provider: "assets"},
		{Consumer: "docs", Provider: "assets"},
	}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv: executionSecretEnv,
		Workers: []models.ExecutionWorkerConfig{
			{Name: executionNode, Endpoint: "file://" + mailbox},
			{Name: executionSecondNode, Endpoint: "file://" + mailbox},
		},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	for _, change := range adjust {
		change(repo, &cfg)
	}
	for _, name := range executionPreparePackages {
		repo.SeedPackage("packages", name)
	}
	repo.WriteConfigModel(cfg)
	repo.WriteFile(".gitignore", "dist/\n")
	repo.Commit(fmt.Sprintf("feat(%s): bootstrap the workspace",
		strings.Join(executionPreparePackages, ",")))
	for _, name := range executionPreparePackages {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	return newExecutionRigOver(t, repo, mailbox)
}

// tagExecutionBaseline records one package as already released at a version,
// which is how these scenarios get a repository with a history without
// spending a release on making one.
func tagExecutionBaseline(repo *harness.Repo, name, version string) {
	repo.Git("tag", "-a", name+"@"+version, "-m", "chore(release): "+name+"@"+version)
}

// commitTo writes a file inside every named package and commits them under one
// subject naming exactly those scopes, which is how a scenario decides what
// this run releases.
func (r *executionRig) commitTo(subject string, packages ...string) {
	r.t.Helper()
	for _, name := range packages {
		r.repo.WriteFile(filepath.Join("packages", name, "work.txt"), subject+"\n")
	}
	r.repo.Commit(fmt.Sprintf("feat(%s): %s", strings.Join(packages, ","), subject))
}

// commitPropagatingTo is commitTo with the depth sigil that carries the bump
// on to the consumers of the named packages, which is what makes a claim about
// which edges propagation follows a claim about this repository.
func (r *executionRig) commitPropagatingTo(subject string, packages ...string) {
	r.t.Helper()
	for _, name := range packages {
		r.repo.WriteFile(filepath.Join("packages", name, "work.txt"), subject+"\n")
	}
	r.repo.Commit(fmt.Sprintf("feat(%s)^: %s", strings.Join(packages, ","), subject))
}

// executionPlannedPackages is what `dispat status` says this repository would
// release, which is the only authority on whether a package is in the plan.
func executionPlannedPackages(t *testing.T, rig *executionRig) []string {
	t.Helper()
	status := rig.repo.CommandEnv(rig.env(), "status", "--log-format", "json")
	require.Equal(t, 0, status.Code, "stdout:\n%s\nstderr:\n%s", status.Stdout, status.Stderr)
	var planned []string
	for _, event := range executionEvents(status) {
		// The graph marks a package it would release as changed and every
		// other one as unchanged, and the second word ends in the first, which
		// is why the two are told apart rather than searched for.
		message := event.Str("message")
		if event.Package() != "" && message != "unchanged" && strings.HasSuffix(message, "changed") {
			planned = append(planned, event.Package())
		}
	}
	return planned
}

// executionPrepareTasks are the preparations with exact signed terminal
// finality in the retained first-node ledger.
func executionPrepareTasks(t *testing.T, mailbox string) []string {
	t.Helper()
	var tasks []string
	for _, event := range executionLateJoinLedgerEvents(t, mailbox) {
		if event.Kind == executionSagaTerminalEventKind &&
			strings.HasSuffix(event.Task, ":"+executionPrepareKind) {
			tasks = append(tasks, event.Task)
		}
	}
	return tasks
}

// startWorkersHolding starts one node per name with variables of its own in
// its environment, which is what a claim about a declared value resolving on
// the node rather than here needs: the orchestrator must not be able to
// resolve it.
func (r *executionRig) startWorkersHolding(names []string, capacity int,
	extraEnv ...string) []*executionWorker {
	r.t.Helper()
	workers := make([]*executionWorker, 0, len(names))
	for _, name := range names {
		workers = append(workers, r.startWorker(executionWorkerConfig(r.mailbox,
			func(settings *models.ExecutionConfig) {
				settings.Name = name
				settings.Concurrency = models.Int(capacity)
			}), 0, extraEnv...))
	}
	return workers
}

// executionPreparedReports are the summary lines a run writes about the
// providers it built without releasing them.
func executionPreparedReports(res harness.RunResult) []harness.Event {
	var reports []harness.Event
	for _, event := range executionEvents(res) {
		if event.Str("message") == "provider prepared, not released" {
			reports = append(reports, event)
		}
	}
	return reports
}

// TestExecutionUnselectedProviderIsPreparedNotReleased is conformance vector 9:
// a consumer's build reads what its provider produces whether or not this run
// releases the provider, so the run builds the provider once, hands its bytes
// to every consumer, and releases nothing of it.
func TestExecutionUnselectedProviderIsPreparedNotReleased(t *testing.T) {
	sink := newWebhookSink(t)
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Webhooks = []models.WebhookConfig{{URL: sink.srv.URL}}
	})
	rig.commitTo("the page and the manual use the new asset", "docs", "ui")
	assert.ElementsMatch(t, []string{"docs", "ui"}, executionPlannedPackages(t, rig),
		"the provider is not in the plan: only its consumers changed")
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, 1, executionBuildCount(rig, "assets"),
		"the provider was built once for both consumers: %v", rig.runs())
	assert.Equal(t, []string{"assets:" + executionPrepareKind}, executionPrepareTasks(t, rig.mailbox),
		"and it was built as a preparation rather than as a release\nstdout:\n%s", res.Stdout)

	produced := executionProbeValues(rig, "inputs")
	require.Contains(t, produced, "assets")
	bundle := produced["assets"]
	assert.Contains(t, bundle, executionPrepareBaseline,
		"a prepared provider builds at the version it already carries")
	assert.Equal(t, bundle, produced["ui"], "ui read exactly the bytes the preparation produced")
	assert.Equal(t, bundle, produced["docs"], "and so did docs")

	assert.ElementsMatch(t, []string{
		"assets@" + executionPrepareBaseline, "docs@" + executionPrepareBaseline,
		"solo@" + executionPrepareBaseline, "ui@" + executionPrepareBaseline,
		"docs@1.1.0", "ui@1.1.0",
	}, rig.repo.TagList(), "the provider carries no new tag")
	assert.NoFileExists(t, rig.repo.Path("packages", "assets", "CHANGELOG.md"),
		"and no changelog entry")
	for _, payload := range sink.payloads(t) {
		assert.NotEqualf(t, "assets", payload["package"],
			"no event of this run claims anything about the provider: %v", payload)
	}

	reports := executionPreparedReports(res)
	require.Len(t, reports, 1, "the run reports what it built and did not release\nstdout:\n%s", res.Stdout)
	assert.Equal(t, "assets", reports[0].Package())
	assert.Equal(t, "completed", reports[0].Str("computation"))
	assert.Equal(t, "admitted", reports[0].Str("artifacts"))
	assert.Equal(t, "none", reports[0].Str("publication"))
	assert.NotEmpty(t, rig.branches(), "signed prepared task and ledger refs remain for recovery")
	stopAll(t, workers)
}

// TestExecutionPreparedProviderFailureBlocksItsConsumers: a provider that
// could not be built is a prerequisite that was not met, so every consumer of
// it fails at its build stage with the integrity code naming the provider, the
// provider is not built again for the second consumer, and a package that
// reads none of it releases as usual.
func TestExecutionPreparedProviderFailureBlocksItsConsumers(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionPrepareFailingBuild}
	})
	rig.commitTo("the page, the manual and the standalone all changed", "docs", "solo", "ui")
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)
	defer func() {
		for index, reply := range stopAll(t, workers) {
			if t.Failed() {
				t.Logf("failed-preparation peer %d stdout:\n%s\nstderr:\n%s", index, reply.Stdout, reply.Stderr)
			}
		}
	}()

	res := rig.release()

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	failedConsumers := make(map[string]string)
	for _, event := range executionEvents(res) {
		if event.Str("message") == "summary" && event.Str("status") == "failed" {
			failedConsumers[event.Package()] = event.Str("error")
		}
	}
	for _, name := range []string{"ui", "docs"} {
		assert.Truef(t, harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, name),
			"%s failed with the signed prepared-provider integrity code\nstdout:\n%s", name, res.Stdout)
		assert.Containsf(t, failedConsumers[name], `blocked by "assets"`,
			"%s failed with the exact missing provider\nstdout:\n%s", name, res.Stdout)
	}
	assert.Equal(t, 1, executionBuildCount(rig, "assets"),
		"the failed preparation was not attempted again for the second consumer: %v", rig.runs())
	assert.ElementsMatch(t, []string{"build", "build"}, executionFailedStages(res),
		"both consumers failed at their build stage\nstdout:\n%s", res.Stdout)
	assert.True(t, rig.repo.IsTagged("solo@1.1.0"),
		"a package that reads nothing of the provider released: %v", rig.repo.TagList())
	assert.False(t, rig.repo.IsTagged("ui@1.1.0"))
	assert.False(t, rig.repo.IsTagged("docs@1.1.0"))

	reports := executionPreparedReports(res)
	require.Len(t, reports, 1)
	assert.Equal(t, "failed", reports[0].Str("computation"))
	assert.Equal(t, "none", reports[0].Str("artifacts"))
}

// TestExecutionDevDependencyOutputReachesConsumer is conformance vector 22a: a
// build-only edge supplies bytes exactly as a runtime edge does, even where
// the release rules propagate nothing along it. The propagation kinds decide
// whether a change in the provider releases the consumer; they decide nothing
// about what the consumer's build may read.
func TestExecutionDevDependencyOutputReachesConsumer(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Dependencies = []models.DependencyConfig{
			{Consumer: "ui", Provider: "assets"},
			{Consumer: "docs", Provider: "assets", Kind: "devDependencies"},
		}
	})

	rig.commitPropagatingTo("the asset itself changed", "assets")
	planned := executionPlannedPackages(t, rig)
	assert.Contains(t, planned, "assets")
	assert.Contains(t, planned, "ui", "a runtime consumer follows its provider")
	assert.NotContains(t, planned, "docs",
		"a development consumer does not: the propagation kinds exclude the edge")

	// The release of the provider and of the consumer that follows it is taken
	// as read, so that the run under test is one where the provider is in no
	// plan at all and the development edge is the only thing left.
	tagExecutionBaseline(rig.repo, "assets", "1.1.0")
	tagExecutionBaseline(rig.repo, "ui", "1.1.0")
	rig.commitTo("the manual changed on its own", "docs")
	assert.Equal(t, []string{"docs"}, executionPlannedPackages(t, rig))
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
		WaitForDiagnostic(executionPreparedProviderSettlementWait, func() {
			t.Logf("retained signed ledger at stalled provider: %+v",
				executionLateJoinLedgerEvents(t, rig.mailbox))
			for index, worker := range workers {
				stopped := worker.stop(t)
				t.Logf("worker %d stdout:\n%s\nstderr:\n%s", index, stopped.Stdout, stopped.Stderr)
			}
		})

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, []string{"assets:" + executionPrepareKind}, executionPrepareTasks(t, rig.mailbox),
		"the development provider was built although nothing propagates along the edge; stdout:\n%s\nstderr:\n%s",
		res.Stdout, res.Stderr)
	produced := executionProbeValues(rig, "inputs")
	require.Contains(t, produced, "docs")
	assert.Equal(t, produced["assets"], produced["docs"],
		"and the consumer's build read exactly what it produced")
	assert.True(t, rig.repo.IsTagged("docs@1.1.0"))
	assert.Equal(t, 2, rig.repo.TagCount("assets@"),
		"the provider released nothing: %v", rig.repo.TagList())
	stopAll(t, workers)
}

// TestExecutionDependencyCycleFailsBeforeDispatch is conformance vector 22b: a
// cyclic dependency graph has no publish order, so the run is refused where
// every other repository-scoped error is refused, with nothing offered to a
// mailbox and no lock left behind.
func TestExecutionDependencyCycleFailsBeforeDispatch(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Dependencies = append(cfg.Dependencies,
			models.DependencyConfig{Consumer: "assets", Provider: "ui"})
	})
	rig.commitTo("both ends of the cycle changed", "assets", "ui")

	res := rig.release()

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.True(t, harness.IsCodePresent(executionEvents(res), "E200"),
		"a cyclic graph is refused before a plan exists\nstdout:\n%s", res.Stdout)
	assert.Empty(t, rig.runs(), "no stage of any package ran")
	assert.Empty(t, rig.branches(), "and the mailbox was never written to")
	assert.Empty(t, executionLockRefs(t, rig.origin), "and no lock was left on the remote")
}

// executionLockRefs are the release-lock refs a remote holds, which after a
// refused run is none.
func executionLockRefs(t *testing.T, bare string) []string {
	t.Helper()
	var held []string
	for _, ref := range strings.Fields(bareGit(t, bare, "for-each-ref", "--format=%(refname)")) {
		if strings.Contains(ref, "dispat-release-lock") {
			held = append(held, ref)
		}
	}
	return held
}

// newExecutionRegistryEdgeWorkspace is the fixture both registry-edge
// scenarios are driven through: every provider relation is the publish one, so
// a consumer's first task waits for its provider's publication, and every
// stage records the window it occupied so that "before" is a measurement
// rather than a claim.
//
// The provider's publish occupies a window of its own, because a publication
// that took no time at all would make "the consumer built afterwards" true of
// a run that never waited for anything.
func newExecutionRegistryEdgeWorkspace(t *testing.T, assetsPublish string,
	assetsBeforePublish ...string) *executionRig {
	t.Helper()
	return newExecutionPrepareWorkspace(t, func(repo *harness.Repo, cfg *models.File) {
		mark := repo.TsmarkScript("timeline.log", "$DISPAT_PACKAGE-$DISPAT_STAGE", time.Second)
		cfg.IsBuildWaitingPublish = models.StageRelationOf(true)
		cfg.Scripts["build"] = models.Script{executionPrepareBuild, mark}
		cfg.Scripts["publish"] = models.Script{
			`case "$DISPAT_PACKAGE" in assets) ` + assetsPublish + ` ;; esac`, mark,
		}
		if len(assetsBeforePublish) != 0 {
			cfg.Scripts["provider-gate"] = models.Script{
				`case "$DISPAT_PACKAGE" in assets) ` + assetsBeforePublish[0] + ` ;; esac`,
			}
			space := cfg.Spaces["libs"]
			space.Flow.BeforePublish = []string{"provider-gate"}
			cfg.Spaces["libs"] = space
		}
	})
}

// TestExecutionRegistryEdgeStillWaitsForPublication is conformance vector 11:
// carrying a provider's bytes to its consumer weakens nothing about the
// registry. A space that declares the publish relation still holds every
// consumer's build behind its provider's publication, and the bytes travel as
// well, so the two prerequisites hold at once.
func TestExecutionRegistryEdgeStillWaitsForPublication(t *testing.T) {
	rig := newExecutionRegistryEdgeWorkspace(t, "echo publishing")
	rig.commitTo("everything moved", "assets", "docs", "ui")
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	timeline := rig.repo.Timeline("timeline.log")
	published := harness.Find(t, timeline, "assets-publish")
	for _, name := range []string{"ui", "docs"} {
		harness.AssertSequential(t, published, harness.Find(t, timeline, name+"-build"))
	}
	produced := executionProbeValues(rig, "inputs")
	require.Contains(t, produced, "assets")
	assert.Equal(t, produced["assets"], produced["ui"],
		"and the consumer still received the provider's declared bytes")
	stopAll(t, workers)
}

// A refused publication leaves consumers without publish-ready inputs. Native
// preparation already admitted before the refusal may have completed.
func TestExecutionRegistryEdgeWithdrawsAConsumerWhosePublicationFailed(t *testing.T) {
	for _, mode := range []string{"compilation", "interpretation", "hybrid"} {
		t.Run(mode, func(t *testing.T) {
			rig := newExecutionRegistryEdgeWorkspace(t, "echo publishing", "exit 4")
			assertExecutionRegistryRefusal(t, rig, mode)
		})
	}
}

func TestExecutionRegistryEdgeBlocksConsumersAfterProviderPreparationFailure(t *testing.T) {
	for _, mode := range []string{"compilation", "interpretation", "hybrid"} {
		t.Run(mode, func(t *testing.T) {
			rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
				cfg.Concurrency = []int{executionRegistrySerialCapacity, executionRegistrySerialCapacity}
				cfg.IsBuildWaitingPublish = models.StageRelationOf(true)
				cfg.Scripts[executionRegistryPreparationGateName] = models.Script{executionRegistryPreparationGateScript}
				space := cfg.Spaces["libs"]
				space.Flow.BeforeSign = []string{executionRegistryPreparationGateName}
				cfg.Spaces["libs"] = space
			})
			for pkg, stage := range assertExecutionRegistryRefusal(t, rig, mode) {
				require.Equal(t, executionRegistrySignKind, stage, "%s skips before its build can be admitted", pkg)
			}
		})
	}
}

const (
	executionRegistrySerialCapacity        = 1
	executionRegistryPreparationGateName   = "provider-preparation-gate"
	executionRegistryPreparationGateScript = `case "$DISPAT_PACKAGE" in assets) exit 4 ;; esac`
	executionRegistryGraphKind             = "choreography-graph-root"
	executionRegistryGraphSignaturePath    = "dispat/choreography-graph-root.sig"
	executionRegistrySignKind              = "sign"
	executionRegistryBuildKind             = "build"
	executionRegistryPublishKind           = "publish"
	executionRegistrySkippedOutcome        = "skipped"
	executionRegistryCausalSkipCount       = 1
)

func assertExecutionRegistryRefusal(t *testing.T, rig *executionRig, mode string) map[string]string {
	t.Helper()
	rig.commitTo("everything moved", "assets", "docs", "ui")
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)
	defer stopAll(t, workers)
	res := rig.repo.CommandEnv(rig.env(), "release", "--distribution-mode", mode, "--return-endpoint", rig.returnURL)
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	for _, message := range []string{"first-only task finality could not be persisted", "task graph stalled", "first-node run identity remains for reconciliation"} {
		require.NotContains(t, res.Stdout, message, "the expected provider failure must settle every denied task")
	}
	causalStages := make(map[string]string)
	for _, name := range []string{"ui", "docs"} {
		diagnostics := 0
		for _, event := range executionEvents(res) {
			if event.Package() == name && event.Str("code") == "W194" && event.Str("message") == "skipped" {
				diagnostics++
				assert.Contains(t, event.Str("reason"), "provider assets")
			}
		}
		assert.Equal(t, 1, diagnostics, "%s was reported blocked once\nstdout:\n%s", name, res.Stdout)
		assert.Equalf(t, 0, executionBuildCount(rig, name),
			"nor did it run anywhere: %v", rig.runs())
		causalStages[name] = assertExecutionRegistryBlockedTerminals(t, rig.mailbox, name)
	}
	assert.False(t, rig.repo.IsTagged("assets@1.1.0"), "the provider published nothing")
	assert.False(t, rig.repo.IsTagged("ui@1.1.0"))
	assert.False(t, rig.repo.IsTagged("docs@1.1.0"))
	assertLockCleared(t, rig.repo, rig.origin)
	return causalStages
}

func assertExecutionRegistryBlockedTerminals(t *testing.T, mailbox, pkg string) string {
	t.Helper()
	graphs := executionProtocolRefs(t, mailbox, "dispat-graph-")
	require.Len(t, graphs, 1)
	graphRef := "refs/heads/" + graphs[0]
	document := []byte(bareGit(t, mailbox, "show", graphRef+":"+hybridGraphDocumentPath))
	signature := strings.TrimSpace(bareGit(t, mailbox, "show", graphRef+":"+executionRegistryGraphSignaturePath))
	require.Equal(t, executionSign(executionRegistryGraphKind, executionSecret, document), signature)
	var graph struct {
		Tasks []struct{ Task, Package, Kind string }
	}
	require.NoError(t, json.Unmarshal(document, &graph))
	kinds := make(map[string]string)
	for _, task := range graph.Tasks {
		if task.Package == pkg {
			kinds[task.Task] = task.Kind
		}
	}
	for _, claim := range executionClaimsOf(t, mailbox, pkg) {
		require.Contains(t, kinds, claim.Task, "each accepted claim names an actual graph task")
		assert.Equal(t, models.FlowStageVersion, kinds[claim.Task],
			"%s may claim native version preparation before the provider refuses publication", pkg)
	}
	seen := make(map[string]bool)
	seenKinds := make(map[string]bool)
	causalSkips := 0
	causalStage := ""
	for index, event := range executionLateJoinLedgerEvents(t, mailbox) {
		if event.Kind != "blocked" || event.Package != pkg {
			continue
		}
		document := []byte(bareGit(t, mailbox, "show", event.TaskOID+":dispat/choreography-blocked.json"))
		signature := strings.TrimSpace(bareGit(t, mailbox, "show", event.TaskOID+":dispat/choreography-blocked.sig"))
		require.Equal(t, executionSign("choreography-blocked", executionSecret, document), signature)
		var blocked struct{ Task, Package, BlockedBy, PackageOutcome, ExpectedOID string }
		require.NoError(t, json.Unmarshal(document, &blocked))
		require.Equal(t, event.Task, blocked.Task)
		require.Equal(t, event.Package, blocked.Package)
		require.Equal(t, event.PackageOutcome, blocked.PackageOutcome)
		require.Equal(t, event.PriorTaskOID, blocked.ExpectedOID)
		require.Contains(t, kinds, event.Task, "each signed terminal names this package's actual graph task")
		require.False(t, seen[event.Task], "a task has one blocked terminal")
		t.Logf("signed blocked ledgerIndex=%d task=%s package=%s outcome=%q blocker=%s taskOID=%s", index, event.Task, event.Package, event.PackageOutcome, blocked.BlockedBy, event.TaskOID)
		if event.PackageOutcome == executionRegistrySkippedOutcome {
			causalSkips++
			causalStage = kinds[event.Task]
			require.Equal(t, "assets", blocked.BlockedBy, "the causal skip names its actual provider")
		} else {
			require.Empty(t, event.PackageOutcome, "later blocked tasks do not resettle the package")
			require.Equal(t, pkg, blocked.BlockedBy, "a later denied task names its already-settled package")
			require.Equal(t, executionRegistryCausalSkipCount, causalSkips,
				"a prior signed causal skip precedes every later self-denial")
		}
		if kinds[event.Task] == executionRegistryPublishKind {
			require.True(t, seenKinds[executionRegistryBuildKind], "the signed denied build precedes publication denial")
		}
		seen[event.Task], seenKinds[kinds[event.Task]] = true, true
	}
	require.Equal(t, executionRegistryCausalSkipCount, causalSkips, "the package has exactly one signed causal skip")
	require.True(t, seenKinds[executionRegistryBuildKind], "the denied build has an exact signed terminal and ledger event")
	require.True(t, seenKinds[executionRegistryPublishKind], "the later denied publication also has its own signed terminal and ledger event")
	return causalStage
}

// executionClaimsOf are the claims the run's signed ledger accepted for the
// tasks of one package: which node took which of its tasks, the first node's
// own pickup included.
func executionClaimsOf(t *testing.T, mailbox, packageName string) []executionLateJoinLedgerEvent {
	t.Helper()
	var claims []executionLateJoinLedgerEvent
	for _, event := range executionLateJoinLedgerEvents(t, mailbox) {
		if event.Kind == executionLateJoinClaimKind && strings.HasPrefix(event.Task, packageName+":") {
			claims = append(claims, event)
		}
	}
	return claims
}

// TestExecutionPreparationLeavesThePlanDigestUnchanged: building a provider
// the run does not release adds nothing to Plan(I). The digest the run
// executes is the digest a reader was shown before it started, which is what
// makes the plan a node is held to the plan an operator read.
func TestExecutionPreparationLeavesThePlanDigestUnchanged(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t)
	rig.commitTo("the page and the manual use the new asset", "docs", "ui")
	status := rig.repo.CommandEnv(rig.env(), "status", "--log-format", "json")
	require.Equal(t, 0, status.Code, "stdout:\n%s\nstderr:\n%s", status.Stdout, status.Stderr)
	want := planDigestOf(t, status)
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 2)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, want, planDigestOf(t, res),
		"the run that prepared a provider executed the plan the reader was shown")
	require.Len(t, executionPrepareTasks(t, rig.mailbox), 1, "and it really did prepare one")
	assert.NotContains(t, executionPlannedPackages(t, rig), "assets",
		"and the provider is no more pending afterwards than it was before")
	stopAll(t, workers)
}

// executionPrepareEnvProbe records what a prepared build was told about the
// package it was building, which is the one thing a script of that package
// could use to tell a preparation from a release.
const executionPrepareEnvProbe = `printf '%s %s %s\n' probe-env "$DISPAT_PACKAGE" ` +
	`"$DISPAT_STAGE/$DISPAT_BUMP/$DISPAT_NEW_VERSION/${TRAVELLED:-unset}" >> "$DISPAT_IT_EXECUTION_LOG"`

// TestExecutionAPreparedBuildIsToldItIsNotReleasing: a prepared provider's
// scripts read the environment `dispat run` gives the same package, so a
// script cannot behave differently because somebody else's release happened to
// need its output. The declared environment still resolves on the node that
// runs the command, which is what keeps a secret out of a mailbox.
func TestExecutionAPreparedBuildIsToldItIsNotReleasing(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionPrepareBuild, executionPrepareEnvProbe}
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		space := cfg.Spaces["libs"]
		space.Env = map[string]string{"TRAVELLED": "$DISPAT_IT_EXECUTION_NODE_NAME"}
		cfg.Spaces["libs"] = space
	})
	rig.commitTo("the page uses the new asset", "ui")
	workers := rig.startWorkersHolding([]string{executionNode, executionSecondNode}, 2,
		"DISPAT_IT_EXECUTION_NODE_NAME=resolved-on-the-node")

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	environments := executionProbeValues(rig, "env")
	require.Contains(t, environments, "assets")
	assert.Equal(t, "build/none/"+executionPrepareBaseline+"/resolved-on-the-node", environments["assets"],
		"the prepared build ran the build stage, bumped nothing, and kept the version it carries")
	assert.Equal(t, "build/minor/1.1.0/resolved-on-the-node", environments["ui"],
		"and the consumer's own release is a release")
	assert.NotContains(t, res.Stdout, "resolved-on-the-node",
		"a declared value is resolved on the node and never written here")
	assert.NotContains(t, executionMailboxDocuments(t, rig.mailbox), "resolved-on-the-node",
		"and never reaches a mailbox")
	stopAll(t, workers)
}

// pinPreparedPackage gives one package a placement of its own, through the
// root file's `packages` override layer.
func pinPreparedPackage(name string, placement *models.RunOnly) func(*harness.Repo, *models.File) {
	return func(_ *harness.Repo, cfg *models.File) {
		if cfg.Packages == nil {
			cfg.Packages = map[string]models.PackageConfig{}
		}
		entry := cfg.Packages[name]
		entry.RunOnly = placement
		cfg.Packages[name] = entry
	}
}

// TestExecutionPreparedProviderObeysItsOwnPlacement: a preparation is that
// package's build frame, so it is placed by that package's own `runOnly`. A
// provider pinned to the machine the release was started on is built there
// although this run releases nothing of it, and its result object directly
// parents the consumer assignment on a worker.
func TestExecutionPreparedProviderObeysItsOwnPlacement(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		// Which branch the consumers were handed is a debug decision rather
		// than user-visible progress, and it is part of the claim.
		cfg.LogLevel = "debug"
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyBoth)
	}, pinPreparedPackage("assets", placedOn(models.RunOnlyOrchestrator, models.RunOnlyOrchestrator)))
	rig.commitTo("the page and the manual use the new asset", "docs", "ui")
	workers := rig.startWorkersHolding([]string{executionNode, executionSecondNode}, 2)
	carriers := newExecutionCarrierWatch(t, rig.mailbox)

	res := rig.release()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	placed := rig.nodesByPackage()
	started, isStarted := executionLine(res, "plan fixed")
	require.True(t, isStarted, "the signed run reports its first-node identity")
	assert.Equal(t, started.Str("node"), placed["assets"],
		"the pinned preparation ran here: %v", rig.runs())
	assert.Equal(t, []string{"assets:" + executionPrepareKind}, executionPrepareTasks(t, rig.mailbox))
	for _, name := range []string{"ui", "docs"} {
		assert.Contains(t, []string{executionNode, executionSecondNode}, placed[name],
			"%s was still delegated: %v", name, rig.runs())
	}
	produced := executionProbeValues(rig, "inputs")
	bundle := produced["assets"]
	require.NotEmpty(t, bundle)
	assert.Contains(t, bundle, started.Str("node"), "the bytes say where they were built")
	assert.Equal(t, bundle, produced["ui"], "and the node read exactly them")
	carried := carriers.seen()
	assert.Contains(t, carried["ui:build"], "assets:prepare",
		"the prepared provider result directly parents the consumer assignment")
	assert.False(t, rig.repo.IsTagged("assets@1.1.0"), "the provider still released nothing")
	stopAll(t, workers)
}

// TestExecutionPreparedProviderObeysItsOwnPlatforms: a preparation is held to
// the provider's own `buildPlatforms`, because a package that may only be
// built on one platform may only be built there whoever asked for it. Nothing
// in the pool satisfies them here, so the consumers fail at their build stage
// with the integrity code rather than reading bytes built on the wrong machine.
func TestExecutionPreparedProviderObeysItsOwnPlatforms(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Packages = map[string]models.PackageConfig{
			"assets": {BuildPlatforms: []string{"plan9/mips"}},
		}
		cfg.Execution.Timeouts.Admission = executionUnavailablePlatformAdmissionSeconds
	})
	rig.commitTo("the page and the manual use the new asset", "docs", "ui")
	workers := rig.startWorkersHolding([]string{executionNode, executionSecondNode}, 2)

	res := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
		WaitForDiagnostic(executionUnavailablePlatformWait, func() {
			t.Logf("signed prepared-platform ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
		})

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Equal(t, 0, executionBuildCount(rig, "assets"),
		"a provider nothing could build was never built: %v", rig.runs())
	for _, name := range []string{"ui", "docs"} {
		assert.Truef(t, harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, name),
			"%s failed with the integrity code\nstdout:\n%s", name, res.Stdout)
	}
	assert.True(t, rig.repo.IsTagged("solo@"+executionPrepareBaseline))
	assert.False(t, rig.repo.IsTagged("ui@1.1.0"))
	reports := executionPreparedReports(res)
	require.Len(t, reports, 1)
	assert.Equal(t, "failed", reports[0].Str("computation"))
	assert.Empty(t, reports[0].Str("worker"), "nothing was placed anywhere to name")
	stopAll(t, workers)
}

// TestExecutionAPreparationThatFailedHereIsTheConsumersFailure: a preparation
// placed on the machine the release was started on fails its consumers exactly
// as a delegated one does, with the part of the frame that failed named in the
// orchestrator's own words.
func TestExecutionAPreparationThatFailedHereIsTheConsumersFailure(t *testing.T) {
	rig := newExecutionPrepareWorkspace(t, func(_ *harness.Repo, cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionPrepareFailingBuild}
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyBoth)
		cfg.Execution.Timeouts.Admission = executionFailedPreparedProviderAdmissionSeconds
	}, pinPreparedPackage("assets", placedOn(models.RunOnlyOrchestrator, models.RunOnlyOrchestrator)))
	rig.commitTo("the page, the manual and the standalone all changed", "docs", "solo", "ui")
	workers := rig.startWorkersHolding([]string{executionNode, executionSecondNode}, 2)
	defer func() {
		if t.Failed() {
			t.Logf("signed provider and solo task ledger on assertion failure: %+v",
				executionLateJoinLedgerEvents(t, rig.mailbox))
		}
	}()

	startedRelease := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	res := startedRelease.WaitForDiagnostic(executionPreparedProviderSettlementWait, func() {
		stdout, stderr := startedRelease.CapturedOutput()
		t.Logf("first-node stdout:\n%s\nstderr:\n%s", stdout, stderr)
		t.Logf("signed provider failure ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
		for index, worker := range workers {
			stopped := worker.proc.KillForDiagnostic(executionPreparedProviderWorkerDiagnosticWait)
			t.Logf("worker %d stdout:\n%s\nstderr:\n%s", index, stopped.Stdout, stopped.Stderr)
		}
	})

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	started, isStarted := executionLine(res, "plan fixed")
	require.True(t, isStarted, "the failed run reports its first-node identity")
	assert.Equal(t, started.Str("node"), rig.nodesByPackage()["assets"],
		"the preparation that failed ran here: %v", rig.runs())
	for _, name := range []string{"ui", "docs"} {
		assert.Truef(t, harness.IsCodePresentForPackage(executionEvents(res), executionIntegrityCode, name),
			"%s failed with the integrity code\nstdout:\n%s", name, res.Stdout)
	}
	assert.True(t, rig.repo.IsTagged("solo@1.1.0"),
		"a package that reads nothing of it released: %v", rig.repo.TagList())
	reports := executionPreparedReports(res)
	require.Len(t, reports, 1)
	assert.Equal(t, "failed", reports[0].Str("computation"))
	stopAll(t, workers)
}

// The two gate files of the `none` fixture's rendezvous: each build opens its
// own and then refuses to go on until the other's is open. The consumer's is
// the file the scenario names, and the provider's sits beside it, so that one
// variable carries both between three processes.
const (
	stageRelationConsumerGate = `"$DISPAT_IT_EXECUTION_GATE"`
	stageRelationProviderGate = `"$DISPAT_IT_EXECUTION_GATE.infra"`
)

// stageRelationRendezvous is one half of a meeting between two builds: it
// opens this build's gate and waits for the other's, and it fails the build
// rather than carrying on when the other never arrives.
//
// That is what makes the overlap a fact about the run rather than a fact about
// the machine's load. Two builds that were never in flight together cannot
// both pass this, so the release either completes, which proves they were, or
// fails, which the scenario reads as the ordering it was asserting against.
func stageRelationRendezvous(own, other string) string {
	return `touch ` + own + ` && { i=0; while [ ! -f ` + other + ` ]; do ` +
		`[ $i -lt 600 ] || exit 7; sleep 0.05; i=$((i+1)); done; }`
}

// stageRelationNoneBuild is the infrastructure build of the `none` fixture.
var stageRelationNoneBuild = executionRecordingScript + " &&\n" +
	stageRelationRendezvous(stageRelationProviderGate, stageRelationConsumerGate) + ` &&
mkdir -p dist && printf 'infra %s\n' "$DISPAT_NEW_VERSION" > dist/plan.tf`

// stageRelationNoneConsumerBuild is the application build: it meets the
// provider's build and records whether the provider's declared output folder
// was in the checkout it was given.
var stageRelationNoneConsumerBuild = executionRecordingScript + " &&\n" +
	stageRelationRendezvous(stageRelationConsumerGate, stageRelationProviderGate) + ` &&
{ [ -d ../../infra/infra/dist ] && state=present || state=absent; } &&
printf '%s %s %s\n' probe-inputs "$DISPAT_PACKAGE" "$state" >> "$DISPAT_IT_EXECUTION_LOG"`

// newStageRelationNoneWorkspace is the worked example of the `none` relation
// on two machines: one infrastructure package whose consumers read nothing it
// builds, and one application that deploys onto it.
func newStageRelationNoneWorkspace(t *testing.T) *executionRig {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	mark := repo.TsmarkScript("timeline.log", "$DISPAT_PACKAGE-$DISPAT_STAGE", 0)
	cfg := harness.BaseFile(3, 3)
	cfg.Scripts = map[string]models.Script{
		"infra-build": {stageRelationNoneBuild, mark},
		"app-build":   {stageRelationNoneConsumerBuild, mark},
		"publish":     {mark},
	}
	cfg.Spaces = map[string]models.SpaceConfig{
		"infra": {Path: models.PathList{"packages/infra"},
			BuildOutputs:          []string{"dist"},
			IsBuildWaitingPublish: &models.StageRelation{Build: models.StageWaitNone},
			Flow: &models.SpaceFlowConfig{
				Build: []string{"infra-build"}, Publish: []string{"publish"}}},
		"apps": {Path: models.PathList{"packages/apps"},
			Flow: &models.SpaceFlowConfig{
				Build: []string{"app-build"}, Publish: []string{"publish"}}},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "front", Provider: "infra"}}
	// Both builds are pinned to a node, because the claim is about what a
	// machine that was handed a checkout found in it: a build placed here
	// would read the folder the other build had just written.
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv: executionSecretEnv,
		Workers: []models.ExecutionWorkerConfig{
			{Name: executionNode, Endpoint: "file://" + mailbox},
			{Name: executionSecondNode, Endpoint: "file://" + mailbox},
		},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	repo.SeedPackage("packages/infra", "infra")
	repo.SeedPackage("packages/apps", "front")
	repo.WriteConfigModel(cfg)
	repo.WriteFile(".gitignore", "dist/\n")
	repo.Commit("feat(infra,front): the application deploys onto the infrastructure")
	for _, name := range []string{"infra", "front"} {
		tagExecutionBaseline(repo, name, executionPrepareBaseline)
	}
	return newExecutionRigOver(t, repo, mailbox)
}

// TestStageRelationNoneCarriesNoBuildOutputs is goal 60's claim under §28: a
// relation that says a consumer's build reads nothing the provider builds is a
// declaration the transport obeys. The two builds run at once on two machines,
// the consumer's checkout never holds the provider's declared output folder,
// and the publications still follow one another.
func TestStageRelationNoneCarriesNoBuildOutputs(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "front-build.gate")
	rig := newStageRelationNoneWorkspace(t)
	rig.commitTo("both ends moved", "front", "infra")
	workers := rig.startWorkersHolding([]string{executionNode, executionSecondNode}, 2,
		executionGateEnv+"="+gate)

	res := rig.release(executionGateEnv + "=" + gate)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	placed := rig.nodesByPackage()
	assert.Contains(t, []string{executionNode, executionSecondNode}, placed["front"],
		"the consumer built on a node: %v", rig.runs())
	// The rendezvous is the evidence, and it is the run's own: neither build
	// could get past it until the other had started, so a release that
	// completed at all is a release whose two builds were in flight together.
	// A relation that held the consumer back would have failed it at the gate
	// instead, which is what the exit code above reads.
	timeline := rig.repo.Timeline("timeline.log")
	assert.Equal(t, "absent", executionProbeValues(rig, "inputs")["front"],
		"the consumer's checkout never held the provider's declared outputs")
	harness.AssertSequential(t, harness.Find(t, timeline, "infra-publish"),
		harness.Find(t, timeline, "front-publish"))
	assert.ElementsMatch(t, []string{
		"infra@" + executionPrepareBaseline, "front@" + executionPrepareBaseline,
		"infra@1.1.0", "front@1.1.0",
	}, rig.repo.TagList())
	stopAll(t, workers)
}

// TestStageRelationNoneNeedsNoPreparation: a provider nobody reads is a
// provider nothing has to build. A run whose only pending work is behind a
// `none` relation prepares nothing at all, because the bytes it would carry
// are bytes the consumer declared it does not read.
func TestStageRelationNoneNeedsNoPreparation(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "front-build.gate")
	rig := newStageRelationNoneWorkspace(t)
	// Both gates are opened before the run: the application's build has
	// nobody to meet, because this run builds no provider at all, and that is
	// the claim rather than a deadlock to be waited out.
	require.NoError(t, os.WriteFile(gate, nil, 0o644))
	require.NoError(t, os.WriteFile(gate+".infra", nil, 0o644))
	rig.commitTo("only the application moved", "front")
	assert.Equal(t, []string{"front"}, executionPlannedPackages(t, rig))
	workers := rig.startWorkersHolding([]string{executionNode, executionSecondNode}, 2,
		executionGateEnv+"="+gate)

	res := rig.release(executionGateEnv + "=" + gate)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Empty(t, executionPrepareTasks(t, rig.mailbox),
		"nothing was built for a provider the consumer reads nothing of\nstdout:\n%s", res.Stdout)
	assert.Empty(t, executionPreparedReports(res))
	assert.Equal(t, 0, executionBuildCount(rig, "infra"), "runs: %v", rig.runs())
	assert.Equal(t, "absent", executionProbeValues(rig, "inputs")["front"])
	assert.True(t, rig.repo.IsTagged("front@1.1.0"))
	stopAll(t, workers)
}

// executionMailboxDocuments is every protocol document a mailbox holds, as one
// string, for the claims that are about what a branch does not carry.
func executionMailboxDocuments(t *testing.T, mailbox string) string {
	t.Helper()
	var carried strings.Builder
	for _, line := range strings.Split(bareGit(t, mailbox, "rev-list", "--all", "--objects"), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || !strings.HasSuffix(fields[1], ".json") {
			continue
		}
		carried.WriteString(bareGit(t, mailbox, "cat-file", "-p", fields[0]))
	}
	return carried.String()
}
