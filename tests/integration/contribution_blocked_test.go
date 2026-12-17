//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 60, continued: a consumer a failed provider blocks is blocked the same
// way wherever its build was placed (SPEC 19.3, vectors 70 and 104). `docs`
// is in the plan only through the contribution `core` makes through `ui`,
// and `ui` fails at its prepublication gate. Over a `dependencies` edge, or
// over an optional edge where `docs` also depends on `ui` through `tool`, a
// package this run does not release, over `devDependencies` in
// publish.blockingKinds, the failure cuts the contribution and `docs` is
// skipped with W194; over the optional edge alone `docs` publishes.
//
// Each shape is released twice, on one machine and with `docs`'s build placed
// on a choreographer. Where `docs` is blocked, the choreographer is stopped
// while `ui` builds and resumed once `docs` has settled, so that `docs`'s
// build is placed while `ui` is alive and blocked before any node can claim
// it. Both runs must say the same thing of `docs`: the exit code, its summary
// line, its W194, its webhook delivery and its status in release.finished, and
// its tag.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	blockedConsumerWorkerCapacity  = 1
	blockedConsumerBaselineVersion = "1.0.0"
	blockedConsumerPlannedTag      = "docs@1.0.1"
	blockedConsumerFailureExitCode = 1
	blockedConsumerDeliveryWait    = 10 * time.Second
	blockedConsumerDeliveryTick    = 50 * time.Millisecond
	blockedConsumerMarkerWait      = 60 * time.Second
)

// blockedConsumerShape is one edge set between `docs` and `ui`, and whether
// `ui`'s failure blocks `docs` over it.
type blockedConsumerShape struct {
	name         string
	dependencies []models.DependencyConfig
	isBlocked    bool
}

// blockedConsumerOutcome is what one run says of `docs`.
type blockedConsumerOutcome struct {
	Code              int
	Status, BlockedBy string
	IsBlockedCode     bool
	Delivery          string
	DeliveryCode      string
	DeliveryBlockedBy string
	Finished          string
	IsTagged          bool
}

// expected is what both runs of the shape must say of `docs`.
func (shape blockedConsumerShape) expected() blockedConsumerOutcome {
	if shape.isBlocked {
		return blockedConsumerOutcome{Code: blockedConsumerFailureExitCode, Status: "skipped", BlockedBy: "ui",
			IsBlockedCode: true, Delivery: models.WebhookPackageSkipped, DeliveryCode: "W194",
			DeliveryBlockedBy: "ui", Finished: "skipped"}
	}
	return blockedConsumerOutcome{Code: blockedConsumerFailureExitCode, Status: "published",
		Delivery: models.WebhookPackagePublished, Finished: "published", IsTagged: true}
}

// blockedConsumerSink receives the run's webhooks and opens the marker the
// failing gate waits for once `docs`'s build has started, which the
// orchestrator says only after it admitted the build.
type blockedConsumerSink struct {
	mu       sync.Mutex
	payloads []map[string]any
	srv      *httptest.Server
}

func newBlockedConsumerSink(t *testing.T, buildStarted string) *blockedConsumerSink {
	t.Helper()
	s := &blockedConsumerSink{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var payload map[string]any
		body, err := io.ReadAll(req.Body)
		if err == nil && json.Unmarshal(body, &payload) == nil {
			s.mu.Lock()
			s.payloads = append(s.payloads, payload)
			s.mu.Unlock()
			if payload["event"] == models.WebhookStageStarted && payload["package"] == "docs" &&
				payload["stage"] == "build" {
				_ = os.WriteFile(buildStarted, nil, 0o644)
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// find is the first delivery the predicate accepts, waiting for it while the
// queue drains.
func (s *blockedConsumerSink) find(t *testing.T, isWanted func(map[string]any) bool) map[string]any {
	t.Helper()
	var found map[string]any
	assert.Eventually(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, payload := range s.payloads {
			if isWanted(payload) {
				found = payload
				return true
			}
		}
		return false
	}, blockedConsumerDeliveryWait, blockedConsumerDeliveryTick)
	return found
}

// blockedConsumerMarkers are the files the scripts and the test meet at:
// `ui`'s build has started, the choreographer is stopped, `docs`'s build was
// admitted, and `docs` has settled.
type blockedConsumerMarkers struct {
	uiBuilding, frozen, docsBuilding, docsSettled string
}

func newBlockedConsumerMarkers(t *testing.T) blockedConsumerMarkers {
	t.Helper()
	dir := t.TempDir()
	return blockedConsumerMarkers{uiBuilding: filepath.Join(dir, "ui.building"),
		frozen: filepath.Join(dir, "worker.frozen"), docsBuilding: filepath.Join(dir, "docs.building"),
		docsSettled: filepath.Join(dir, "docs.settled")}
}

// writeBlockedConsumerWorkspace lays out `core`, `ui`, `tool` and `docs`, all
// at 1.0.0, with `core` changed with `^^`. `ui`'s build waits for the
// choreographer to be stopped, its gate fails once `docs`'s build was
// admitted, and `docs`'s outcome scripts say that it has settled.
func writeBlockedConsumerWorkspace(t *testing.T, repo *harness.Repo, shape blockedConsumerShape,
	sink *blockedConsumerSink, markers blockedConsumerMarkers, adjust func(*models.File)) {
	t.Helper()
	cfg := harness.BaseFile(contributionConcurrency)
	cfg.Scripts = map[string]models.Script{
		"build": {`[ "$DISPAT_PACKAGE" != ui ] || { touch ` + harness.ShQuote(markers.uiBuilding) + `; ` +
			lockLossWait(`[ -f `+harness.ShQuote(markers.frozen)+` ]`) + `; }`},
		"gate": {`[ "$DISPAT_PACKAGE" != ui ] || { ` +
			lockLossWait(`[ -f `+harness.ShQuote(markers.docsBuilding)+` ]`) + `; exit 1; }`},
		"publish": {`true`},
		"settled": {`[ "$DISPAT_PACKAGE" != docs ] || touch ` + harness.ShQuote(markers.docsSettled)},
	}
	kinds := []string{"dependencies", "peerDependencies", "devDependencies"}
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages/libs"}, IsBuildWaitingPublish: models.StageRelationOf(false),
			Publish: &models.PublishConfig{BlockingKinds: &kinds},
			Flow: &models.SpaceFlowConfig{Build: []string{"build"}, BeforePublish: []string{"gate"},
				Publish: []string{"publish"}, OnFail: []string{"settled"}, OnSkip: []string{"settled"}}},
	}
	cfg.Dependencies = shape.dependencies
	cfg.Webhooks = []models.WebhookConfig{{URL: sink.srv.URL}}
	adjust(&cfg)
	repo.WriteConfigModel(cfg)
	packages := []string{"core", "ui", "tool", "docs"}
	for _, name := range packages {
		repo.WriteFile("packages/libs/"+name+"/package.json",
			`{"name": "@acme/`+name+`", "version": "`+blockedConsumerBaselineVersion+`"}`)
	}
	repo.Commit("chore: lay out the workspace")
	for _, name := range packages {
		repo.Git("tag", name+"@"+blockedConsumerBaselineVersion)
	}
	repo.WriteFile("packages/libs/core/change.txt", "x\n")
	repo.Commit("feat(core)^^: the change reaches docs through ui")
}

// placeBlockedConsumerBuilds keeps every build here but `docs`'s, which only
// the choreographer reading mailbox may run.
func placeBlockedConsumerBuilds(mailbox string) func(*models.File) {
	return func(cfg *models.File) {
		cfg.Scripts["build"] = append(models.Script{executionRecordingScript}, cfg.Scripts["build"]...)
		cfg.RunOnly = placedOn(models.RunOnlyOrchestrator, models.RunOnlyBoth)
		pinPackages(map[string]*models.RunOnly{"docs": placedOn(models.RunOnlyWorker, models.RunOnlyBoth)})(cfg)
		cfg.Execution = &models.ExecutionConfig{
			SecretEnv: executionSecretEnv,
			Workers:   []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
			Timeouts:  &models.ExecutionTimeoutsConfig{Preflight: 30},
		}
	}
}

// releaseWithAFrozenWorker runs the rig's release with its one choreographer
// stopped from the moment `ui` builds until `docs` has settled, when blocked
// says so; otherwise the choreographer runs throughout.
func releaseWithAFrozenWorker(t *testing.T, rig *executionRig, worker *executionWorker,
	markers blockedConsumerMarkers, isFrozen bool) harness.RunResult {
	t.Helper()
	if !isFrozen {
		require.NoError(t, os.WriteFile(markers.frozen, nil, 0o644))
		return rig.release()
	}
	proc := rig.repo.StartCommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	require.True(t, executionWaitLateJoinMarker(markers.uiBuilding, blockedConsumerMarkerWait), "ui never built")
	worker.proc.Signal(syscall.SIGSTOP)
	require.NoError(t, os.WriteFile(markers.frozen, nil, 0o644))
	isSettled := executionWaitLateJoinMarker(markers.docsSettled, blockedConsumerMarkerWait)
	worker.proc.Signal(syscall.SIGCONT)
	assert.True(t, isSettled, "docs settled while no node could claim its build")
	return proc.Wait()
}

// releaseBlockedConsumer releases the shape once and reads what the run says
// of `docs`.
func releaseBlockedConsumer(t *testing.T, shape blockedConsumerShape, isDistributed bool) blockedConsumerOutcome {
	t.Helper()
	repo := harness.New(t)
	markers := newBlockedConsumerMarkers(t)
	sink := newBlockedConsumerSink(t, markers.docsBuilding)
	var mailbox string
	adjust := func(*models.File) {}
	if isDistributed {
		mailbox = executionMailbox(t)
		adjust = placeBlockedConsumerBuilds(mailbox)
	}
	writeBlockedConsumerWorkspace(t, repo, shape, sink, markers, adjust)
	var res harness.RunResult
	if isDistributed {
		rig := newExecutionRigOver(t, repo, mailbox)
		workers := rig.startWorkers([]string{executionNode}, blockedConsumerWorkerCapacity)
		res = releaseWithAFrozenWorker(t, rig, workers[0], markers, shape.isBlocked)
		stopAll(t, workers)
		_, isBuilt := rig.nodesByPackage()["docs"]
		assert.Equal(t, !shape.isBlocked, isBuilt,
			"docs's build ran only where ui's failure leaves it a contribution: %v", rig.runs())
	} else {
		require.NoError(t, os.WriteFile(markers.frozen, nil, 0o644))
		res = repo.Release()
	}
	t.Logf("stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	outcome := blockedConsumerOutcome{Code: res.Code,
		IsBlockedCode: harness.IsCodePresentForPackage(res.Events, "W194", "docs"),
		IsTagged:      repo.IsTagged(blockedConsumerPlannedTag)}
	for _, event := range res.Events {
		if event.Package() == "docs" && event.Str("message") == "summary" {
			outcome.Status, outcome.BlockedBy = event.Str("status"), event.Str("blockedBy")
		}
	}
	delivery := sink.find(t, func(payload map[string]any) bool {
		return payload["package"] == "docs" && (payload["event"] == models.WebhookPackageSkipped ||
			payload["event"] == models.WebhookPackageFailed || payload["event"] == models.WebhookPackagePublished)
	})
	outcome.Delivery, outcome.DeliveryCode, outcome.DeliveryBlockedBy =
		str(delivery["event"]), str(delivery["code"]), str(delivery["blockedBy"])
	finished := sink.find(t, func(payload map[string]any) bool {
		return payload["event"] == models.WebhookReleaseFinished
	})
	packages, _ := finished["packages"].([]any)
	for _, entry := range packages {
		if line, isLine := entry.(map[string]any); isLine && line["package"] == "docs" {
			outcome.Finished = str(line["status"])
		}
	}
	return outcome
}

// TestReleaseBlocksAConsumerAlikeWhereverItsBuildIsPlaced: vectors 70 and
// 104 under vector 79's plan, each released on one machine and with `docs`'s
// build placed on a choreographer, which cannot claim it before `ui` fails. Over a
// required edge, and through `tool`, an unreleased package `docs` depends on
// over a blocking kind, `docs` is skipped with W194 naming `ui` in both runs,
// with the same summary line, `package.skipped` delivery and release.finished
// status, and no tag; over the optional edge alone it publishes in both.
func TestReleaseBlocksAConsumerAlikeWhereverItsBuildIsPlaced(t *testing.T) {
	core := models.DependencyConfig{Consumer: "ui", Provider: "core"}
	optional := models.DependencyConfig{Consumer: "docs", Provider: "ui", Kind: "optionalDependencies"}
	toolOnUI := models.DependencyConfig{Consumer: "tool", Provider: "ui", Kind: "devDependencies"}
	for _, shape := range []blockedConsumerShape{
		{name: "through an unreleased package", isBlocked: true, dependencies: []models.DependencyConfig{
			core, optional, toolOnUI, {Consumer: "docs", Provider: "tool", Kind: "devDependencies"}}},
		{name: "over the optional edge alone", dependencies: []models.DependencyConfig{core, optional, toolOnUI}},
		{name: "over a required edge", isBlocked: true, dependencies: []models.DependencyConfig{
			core, {Consumer: "docs", Provider: "ui"}}},
	} {
		t.Run(shape.name, func(t *testing.T) {
			local := releaseBlockedConsumer(t, shape, false)
			assert.Equal(t, shape.expected(), local, "on one machine")
			distributed := releaseBlockedConsumer(t, shape, true)
			assert.Equal(t, local, distributed, "with docs's build placed on a choreographer")
		})
	}
}
