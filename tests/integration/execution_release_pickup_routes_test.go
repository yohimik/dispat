// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func executionReleaseWithPickupRoutes(t *testing.T) (harness.RunResult, map[string]int) {
	t.Helper()
	names := packageNames(executionPreparedAheadReleaseCount, "lib")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(claimAheadStartScript+echoBuild+" && "+claimAheadEndScript, executionPreparedAheadReleaseCount)
	cfg.LogLevel = "debug"
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	seedIndependentPackages(repo, names)
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the prepared-ahead release")
	rig := newExecutionRigOver(t, repo, mailbox)
	node := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Concurrency = models.Int(executionPreparedAheadOneSlot)
	})
	node.LogLevel = "debug"
	worker := rig.startWorker(node, 0)
	res := rig.repo.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL,
		"--distribution-mode", "compilation")
	reply := worker.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.Len(t, rig.repo.TagList(), executionPreparedAheadReleaseCount, "every package released")
	counts, events := pinnedLedgerCounts(t, rig.mailbox)
	requireOneSlotReleasePickups(t, rig, names, reply, events)
	return reply, counts
}

type releaseBuildPickupRoute struct {
	task        string
	predecessor string
	kind        string
}

func releaseBuildPickupRoutes(t *testing.T, reply harness.RunResult) map[string]releaseBuildPickupRoute {
	t.Helper()
	routes := make(map[string]releaseBuildPickupRoute)
	for _, event := range executionEvents(reply) {
		var route releaseBuildPickupRoute
		switch event.Str("message") {
		case "claim proposed":
			route = releaseBuildPickupRoute{task: event.Str("task"), kind: "ordinary"}
		case claimAheadProposedMessage:
			route = releaseBuildPickupRoute{
				task: event.Str("task"), predecessor: event.Str(claimAheadPredecessorField), kind: "ahead"}
		case leaseHandoverAttachedText:
			route = releaseBuildPickupRoute{
				task: event.Str(leaseHandoverContinuationField), predecessor: event.Str("task"), kind: "continuation"}
		default:
			continue
		}
		pickup := event.Str("pickup")
		require.NotEmpty(t, pickup, "%+v", event)
		if earlier, found := routes[pickup]; found {
			require.Equal(t, earlier, route, "resending one pickup cannot change its route")
		}
		routes[pickup] = route
	}
	return routes
}

func requireOneSlotReleasePickups(t *testing.T, rig *executionRig, packages []string, reply harness.RunResult,
	ledger []executionLateJoinLedgerEvent) {
	t.Helper()
	started := claimAheadSpans(t, rig)
	require.ElementsMatch(t, packages, started, "the three build commands ran once on one slot")
	require.Empty(t, claimAheadRunning(t, rig), "every started build command reached its end marker")
	routes := releaseBuildPickupRoutes(t, reply)
	claims := make(map[string]executionLateJoinLedgerEvent)
	results := make(map[string]executionLateJoinLedgerEvent)
	terminals := make(map[string]executionLateJoinLedgerEvent)
	firstNodeStages := make(map[string]executionLateJoinLedgerEvent)
	for _, event := range ledger {
		if event.Kind == executionLateJoinClaimKind && strings.HasSuffix(event.Task, ":2:") {
			require.NotContains(t, firstNodeStages, event.Task)
			firstNodeStages[event.Task] = event
		}
		if event.Node != executionNode || !strings.HasSuffix(event.Task, ":1:") {
			continue
		}
		switch event.Kind {
		case executionLateJoinClaimKind:
			require.NotContains(t, claims, event.Task)
			claims[event.Task] = event
		case "result-accepted":
			require.NotContains(t, results, event.Task)
			results[event.Task] = event
		case executionLateJoinTerminalKind:
			require.NotContains(t, terminals, event.Task)
			terminals[event.Task] = event
		}
	}
	require.Len(t, claims, len(packages))
	require.Len(t, results, len(packages))
	require.Len(t, terminals, len(packages))
	require.Len(t, firstNodeStages, len(packages))
	used := make(map[string]bool)
	previous := ""
	for _, pkg := range started {
		task := pkg + ":1:"
		stage, exists := firstNodeStages[pkg+":2:"]
		require.True(t, exists, "missing first-node stage for %s", pkg)
		require.NotEmpty(t, stage.Node)
		require.NotEqual(t, executionNode, stage.Node)
		require.Empty(t, stage.PickupID, "the first node executes its own release stage")
		claim := claims[task]
		require.NotEmpty(t, claim.PickupID, "missing accepted pickup for %s", task)
		require.NotContains(t, used, claim.PickupID)
		used[claim.PickupID] = true
		require.Equal(t, claim.PickupID, results[task].PickupID, "the Result answers the claimed pickup")
		require.Equal(t, claim.PickupID, terminals[task].PickupID, "the terminal decides that pickup")
		route, exists := routes[claim.PickupID]
		require.True(t, exists, "no worker proposal or attached offer for %s (%s)", task, claim.PickupID)
		require.Equal(t, task, route.task)
		switch route.kind {
		case "ordinary":
			require.Empty(t, claim.SettlementLedgerOID)
		case "ahead":
			require.NotEmpty(t, previous)
			require.Equal(t, previous, route.predecessor, "the ahead proposal belongs to the preceding build")
			require.Empty(t, claim.SettlementLedgerOID)
		case "continuation":
			require.NotEmpty(t, previous)
			require.Equal(t, previous, route.predecessor, "the carried offer belongs to the preceding build")
			requireReleaseContinuationSettlement(t, rig.mailbox, claim.SettlementLedgerOID, route.predecessor)
		}
		previous = task
	}
}

func requireReleaseContinuationSettlement(t *testing.T, mailbox, oid, predecessor string) {
	t.Helper()
	require.NotEmpty(t, oid, "the continuation claim names the package settlement")
	document := bareGit(t, mailbox, "show", oid+":dispat/choreography-ledger.json")
	signature := bareGit(t, mailbox, "show", oid+":dispat/choreography-ledger.sig")
	require.Equal(t, executionSign("choreography-ledger", executionSecret, []byte(document)), strings.TrimSpace(signature))
	var record struct {
		Event executionLateJoinLedgerEvent `json:"event"`
	}
	require.NoError(t, json.Unmarshal([]byte(document), &record))
	require.Equal(t, "task-package-settled", record.Event.Kind)
	require.Equal(t, predecessor, record.Event.Task)
}
