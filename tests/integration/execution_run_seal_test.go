// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, compilation: the signed run seal of a completed release. A release
// that built and published every package ends its ledger with a normal seal,
// whatever its first node ran itself, so that a later release from the same
// checkout can retire the run when the first node died before it did.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	sealKind          = "run-sealed"
	sealLedgerFile    = "dispat/choreography-ledger.json"
	sealRunIDLength   = 32
	sealOwnerOnly     = 0o600
	sealNodeCapacity  = 4
	sealProvider      = "alpha"
	sealConsumer      = "beta"
	sealLedgerPrefix  = "dispat-ledger-"
	sealRetiredBuilds = "retiring the run built nothing"
	sealSignScript    = "sign"
	sealSoloPackage   = "core"
	sealLedgerKind    = "choreography-ledger"
	// sealNormalTail and sealAbortedTail end the run seal event of a ledger
	// document, normal and aborted, after its task commit.
	sealNormalTail  = `"taskOid":%q}`
	sealAbortedTail = `"taskOid":%q,"aborted":true}`
)

// sealShape is one release whose seal is read: its packages, the edges
// between them, the nodes it delegates to, where its builds may run and
// whether its packages are signed first, and which package's step fails.
type sealShape struct {
	name     string
	packages []string
	deps     []models.DependencyConfig
	nodes    []string
	build    string
	isSigned bool
	// buildFails and signFails name the package whose build or sign step
	// exits non-zero, for the failed-release rows.
	buildFails string
	signFails  string
}

// newSealRig seeds the shape's workspace: every package built by the
// recording script and published by an echo, on the shape's nodes.
func newSealRig(t *testing.T, shape sealShape) *executionRig {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := harness.BaseFile(sealNodeCapacity, sealNodeCapacity)
	cfg.Scripts = map[string]models.Script{"build": {executionRecordingScript}, "publish": {"echo publishing"}}
	if shape.buildFails != "" {
		cfg.Scripts["build"] = models.Script{executionRecordingScript, sealFailFor(shape.buildFails)}
	}
	flow := buildPublish()
	if shape.isSigned || shape.signFails != "" {
		cfg.Scripts[sealSignScript] = models.Script{"echo signing"}
		if shape.signFails != "" {
			cfg.Scripts[sealSignScript] = models.Script{executionRecordingScript, sealFailFor(shape.signFails),
				"echo signing"}
		}
		flow.Sign = []string{sealSignScript}
	}
	cfg.Spaces = map[string]models.SpaceConfig{"libs": {Path: models.PathList{"packages"}, Flow: flow}}
	cfg.Dependencies = shape.deps
	links := make([]models.ExecutionWorkerConfig, 0, len(shape.nodes))
	for _, node := range shape.nodes {
		links = append(links, models.ExecutionWorkerConfig{Name: node, Endpoint: "file://" + mailbox})
	}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv, Workers: links,
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	cfg.RunOnly = &models.RunOnly{Build: shape.build, Publish: models.RunOnlyBoth}
	for _, name := range shape.packages {
		repo.SeedPackage("packages", name)
	}
	repo.WriteConfigModel(cfg)
	repo.Commit(fmt.Sprintf("feat(%s): bootstrap the workspace", strings.Join(shape.packages, ",")))
	return newExecutionRigOver(t, repo, mailbox)
}

// TestExecutionCompletedCompilationReleaseIsSealedNormally: a compilation
// release in which every package is built once and published ends its
// signed ledger with a normal run seal, not an aborted one. In each row a
// consumer's version or a package's sign step is a first-only task the first
// node runs itself, and its terminal needs no package settlement. So when the first node dies
// before retiring the run locator, the next release from the same checkout
// verifies and retires that run, exits 0 and builds and publishes nothing
// again.
func TestExecutionCompletedCompilationReleaseIsSealedNormally(t *testing.T) {
	skipDistributedModeOnWindows(t)
	pair := []models.DependencyConfig{{Consumer: sealConsumer, Provider: sealProvider}}
	one := []string{executionNode}
	for _, shape := range []sealShape{
		{name: "four packages", packages: executionWorkspacePackages, deps: executionWorkspaceDependencies(),
			nodes: one, build: models.RunOnlyWorker},
		{name: "two packages, one consuming the other", packages: []string{sealProvider, sealConsumer},
			deps: pair, nodes: one, build: models.RunOnlyWorker},
		{name: "four packages on two nodes", packages: executionWorkspacePackages,
			deps: executionWorkspaceDependencies(), nodes: []string{executionNode, executionSecondNode},
			build: models.RunOnlyWorker},
		{name: "four packages, the first node building too", packages: executionWorkspacePackages,
			deps: executionWorkspaceDependencies(), nodes: one, build: models.RunOnlyBoth},
		{name: "four packages, the first node building all", packages: executionWorkspacePackages,
			deps: executionWorkspaceDependencies(), nodes: one, build: models.RunOnlyOrchestrator},
		{name: "one signed package", packages: []string{sealSoloPackage}, nodes: one,
			build: models.RunOnlyWorker, isSigned: true},
	} {
		t.Run(shape.name, func(t *testing.T) {
			rig := newSealRig(t, shape)
			nodes := make([]*executionWorker, 0, len(shape.nodes))
			for _, name := range shape.nodes {
				nodes = append(nodes, rig.startWorker(executionWorkerConfig(rig.mailbox,
					func(settings *models.ExecutionConfig) {
						settings.Name = name
						settings.Concurrency = models.Int(sealNodeCapacity)
					}), 0))
			}
			defer stopAll(t, nodes)

			res := rig.release()
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			require.ElementsMatch(t, shape.packages, executionReleasedPackages(res))
			kind, aborted := sealLedgerHead(t, rig)
			assert.Equal(t, sealKind, kind, "the ledger ends with the run seal")
			assert.False(t, aborted, "a release that published every package is not sealed as aborted")

			builds, tags := len(rig.runs()), rig.repo.TagList()
			locator := sealRetainRun(t, rig)
			second := rig.release()
			require.Equal(t, 0, second.Code, "the completed run is retired\nstdout:\n%s\nstderr:\n%s",
				second.Stdout, second.Stderr)
			_, err := os.Stat(locator)
			require.ErrorIs(t, err, os.ErrNotExist, "the run locator was retired")
			require.Equal(t, builds, len(rig.runs()), sealRetiredBuilds)
			require.ElementsMatch(t, tags, rig.repo.TagList(), "retiring the run published nothing")
		})
	}
}

// TestExecutionFailedCompilationReleaseIsSealedNormally: a compilation
// release in which a consumer's build or sign step fails, in a graph with a
// first-only package task, ends its ledger with a normal run seal: the run
// stopped because a task failed, not because it was cut short. With the run
// locator put back as if the first node died before retiring it, the next
// release retires the run instead of refusing it, attempts the consumer
// again and fails for the same script, and publishes nothing twice: the
// provider's tag is the one the first release wrote.
func TestExecutionFailedCompilationReleaseIsSealedNormally(t *testing.T) {
	skipDistributedModeOnWindows(t)
	pair := []models.DependencyConfig{{Consumer: sealConsumer, Provider: sealProvider}}
	for _, shape := range []sealShape{
		{name: "the consumer's build fails", packages: []string{sealProvider, sealConsumer}, deps: pair,
			nodes: []string{executionNode}, build: models.RunOnlyWorker, buildFails: sealConsumer},
		{name: "the consumer's sign step fails", packages: []string{sealProvider, sealConsumer}, deps: pair,
			nodes: []string{executionNode}, build: models.RunOnlyWorker, signFails: sealConsumer},
	} {
		t.Run(shape.name, func(t *testing.T) {
			rig := newSealRig(t, shape)
			node := rig.startWorker(executionWorkerConfig(rig.mailbox,
				func(settings *models.ExecutionConfig) { settings.Concurrency = models.Int(sealNodeCapacity) }), 0)
			defer stopAll(t, []*executionWorker{node})

			first := rig.release()
			require.Equal(t, 1, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
			require.NotContains(t, executionReleasedPackages(first), sealConsumer)
			kind, aborted := sealLedgerHead(t, rig)
			assert.Equal(t, sealKind, kind, "the ledger ends with the run seal")
			assert.False(t, aborted, "a run that stopped on a failed task is sealed normally")

			tags, attempts := rig.repo.TagList(), sealAttempts(rig, sealConsumer)
			require.Positive(t, attempts, "the first release ran the consumer's failing step")
			locator := filepath.Join(restartReturnRuns(rig), restartActiveRunName)
			if _, err := os.Stat(locator); err != nil {
				locator = sealRetainRun(t, rig)
			}
			second := rig.release()
			output := second.Stdout + second.Stderr
			require.Equal(t, 1, second.Code, "the consumer fails again\nstdout:\n%s\nstderr:\n%s",
				second.Stdout, second.Stderr)
			require.NotContains(t, output, restartUnsealedRunError, "the failed run is retired, not refused")
			_, err := os.Stat(locator)
			require.ErrorIs(t, err, os.ErrNotExist, "the run locator was retired")
			require.Greater(t, sealAttempts(rig, sealConsumer), attempts, "the consumer is attempted again")
			require.Empty(t, executionReleasedPackages(second), "nothing is published twice")
			require.ElementsMatch(t, tags, rig.repo.TagList(), "the tags are the first release's")
		})
	}
}

// TestExecutionCompletedReleaseSealedAbortedByAnOlderBinaryIsRetired: a
// dispat before the executor-owned seal exemption sealed a completed
// four-package release as aborted, because its consumers' version tasks
// settle without a package settlement, and its first node died before it
// retired the run. The ledger's last event is rewritten here as that binary
// signed it. The next release with this binary reads the aborted seal over a
// run whose every task finished as the normal seal those events allow,
// retires the run, exits 0 and builds and publishes nothing again.
func TestExecutionCompletedReleaseSealedAbortedByAnOlderBinaryIsRetired(t *testing.T) {
	skipDistributedModeOnWindows(t)
	shape := sealShape{name: "four packages", packages: executionWorkspacePackages,
		deps: executionWorkspaceDependencies(), nodes: []string{executionNode}, build: models.RunOnlyWorker}
	rig := newSealRig(t, shape)
	node := rig.startWorker(executionWorkerConfig(rig.mailbox,
		func(settings *models.ExecutionConfig) { settings.Concurrency = models.Int(sealNodeCapacity) }), 0)
	defer stopAll(t, []*executionWorker{node})
	first := rig.release()
	require.Equal(t, 0, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	sealAbortAsOlderBinary(t, rig)
	kind, aborted := sealLedgerHead(t, rig)
	require.Equal(t, sealKind, kind)
	require.True(t, aborted, "the ledger ends with the older binary's aborted seal")

	builds, tags := len(rig.runs()), rig.repo.TagList()
	locator := sealRetainRun(t, rig)
	second := rig.release()

	require.Equal(t, 0, second.Code, "the completed run is retired\nstdout:\n%s\nstderr:\n%s",
		second.Stdout, second.Stderr)
	require.NotContains(t, second.Stdout+second.Stderr, restartUnsealedRunError)
	_, err := os.Stat(locator)
	require.ErrorIs(t, err, os.ErrNotExist, "the run locator was retired")
	require.Equal(t, builds, len(rig.runs()), sealRetiredBuilds)
	require.ElementsMatch(t, tags, rig.repo.TagList(), "retiring the run published nothing")
}

// sealAbortAsOlderBinary replaces the normal run seal at the ledger's tip by
// the aborted seal an older binary signed over the same events: the same
// parents and document, with the event marked aborted, signed with the run's
// secret.
func sealAbortAsOlderBinary(t *testing.T, rig *executionRig) {
	t.Helper()
	refs := executionProtocolRefs(t, rig.mailbox, sealLedgerPrefix)
	require.Len(t, refs, 1)
	ref := "refs/heads/" + refs[0]
	head := strings.TrimSpace(bareGit(t, rig.mailbox, "rev-parse", ref))
	document := bareGit(t, rig.mailbox, "cat-file", "blob", head+":"+sealLedgerFile)
	var record struct {
		Event struct {
			TaskOID string `json:"taskOid"`
		} `json:"event"`
	}
	require.NoError(t, json.Unmarshal([]byte(document), &record))
	normal := fmt.Sprintf(sealNormalTail, record.Event.TaskOID)
	require.Equal(t, 1, strings.Count(document, normal), "the seal event ends with its task: %s", document)
	parents := strings.Fields(bareGit(t, rig.mailbox, "show", "-s", "--format=%P", head))
	forger := &executionFakeOrchestrator{t: t, mailbox: rig.mailbox}
	forged := forger.commit(executionMessageOptions{secret: executionSecret, kind: sealLedgerKind, isSigned: true},
		[]byte(strings.Replace(document, normal, fmt.Sprintf(sealAbortedTail, record.Event.TaskOID), 1)),
		parents...)
	bareGit(t, rig.mailbox, "update-ref", ref, forged, head)
}

// sealAttempts is how many times the fixture recorded a script of pkg, on
// any node.
func sealAttempts(rig *executionRig, pkg string) int {
	count := 0
	for _, run := range rig.runs() {
		if run.Package == pkg {
			count++
		}
	}
	return count
}

// sealFailFor is a script line that fails for one package only.
func sealFailFor(pkg string) string { return `test "$DISPAT_PACKAGE" != ` + pkg }

// executionWorkspaceDependencies are the edges of the four-package
// workspace, as newExecutionWorkspace declares them.
func executionWorkspaceDependencies() []models.DependencyConfig {
	return []models.DependencyConfig{
		{Consumer: "ui", Provider: "assets"},
		{Consumer: "docs", Provider: "assets"},
		{Consumer: "app", Provider: "ui"},
		{Consumer: "app", Provider: "docs"},
	}
}

// sealLedgerHead is the kind of the run ledger's last signed event and
// whether it seals the run as aborted.
func sealLedgerHead(t *testing.T, rig *executionRig) (string, bool) {
	t.Helper()
	refs := executionProtocolRefs(t, rig.mailbox, sealLedgerPrefix)
	require.Len(t, refs, 1)
	head := strings.TrimSpace(bareGit(t, rig.mailbox, "rev-parse", "refs/heads/"+refs[0]))
	var record struct {
		Event struct {
			Kind    string `json:"kind"`
			Aborted bool   `json:"aborted"`
		} `json:"event"`
	}
	require.NoError(t, json.Unmarshal([]byte(bareGit(t, rig.mailbox, "show", head+":"+sealLedgerFile)), &record))
	return record.Event.Kind, record.Event.Aborted
}

// sealRetainRun puts the completed release's run locator back, as if the
// first node had died before retiring it, and returns its path.
func sealRetainRun(t *testing.T, rig *executionRig) string {
	t.Helper()
	base := restartReturnRuns(rig)
	entries, err := os.ReadDir(base)
	require.NoError(t, err)
	run := ""
	for _, entry := range entries {
		if entry.IsDir() && len(entry.Name()) == sealRunIDLength {
			require.Empty(t, run, "one run was journaled")
			run = entry.Name()
		}
	}
	require.NotEmpty(t, run)
	locator := filepath.Join(base, restartActiveRunName)
	require.NoError(t, os.WriteFile(locator, []byte(run), sealOwnerOnly))
	return locator
}
