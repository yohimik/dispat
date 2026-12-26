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
	"slices"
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

	sealStopping               = "run-stopping"
	sealMissingSignedSeal      = " has no signed seal"
	sealConsumerPublication    = `with unknown destination outcome for publication task "beta:2:" (see E228)`
	sealUnsettledCode          = "E228"
	sealRemedyGuide            = "A run that stopped before its seal"
	sealRemedyExclusion        = "settle every publication that may have started before returning its exact release lock"
	sealAbortedFinalityMessage = "prior distributed run's aborted seal satisfies normal run finality"
	sealAbortedIncomplete      = "has an aborted seal with incomplete finality"
	sealNoClaimExpired         = "no-claim-expired"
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

	publishFails string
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
	if shape.publishFails != "" {
		cfg.Scripts["publish"] = models.Script{executionRecordingScript, sealFailFor(shape.publishFails), "echo publishing"}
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
	for _, row := range []struct {
		shape       sealShape
		legacyAbort bool
	}{
		{shape: sealShape{name: "the consumer's build fails", packages: []string{sealProvider, sealConsumer}, deps: pair,
			nodes: []string{executionNode}, build: models.RunOnlyWorker, buildFails: sealConsumer}},
		{shape: sealShape{name: "the consumer's sign step fails", packages: []string{sealProvider, sealConsumer}, deps: pair,
			nodes: []string{executionNode}, build: models.RunOnlyWorker, signFails: sealConsumer}},
		{shape: sealShape{name: "the consumer's failed build has a legacy aborted seal", packages: []string{sealProvider, sealConsumer}, deps: pair,
			nodes: []string{executionNode}, build: models.RunOnlyWorker, buildFails: sealConsumer}, legacyAbort: true},
	} {
		shape := row.shape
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
			if row.legacyAbort {
				sealAbortAsOlderBinary(t, rig)
			}

			tags, attempts := rig.repo.TagList(), sealAttempts(rig, sealConsumer)
			providerAttempts := sealAttempts(rig, sealProvider)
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
			if row.legacyAbort {
				require.Contains(t, second.Stdout, sealAbortedFinalityMessage)
			}
			_, err := os.Stat(locator)
			require.ErrorIs(t, err, os.ErrNotExist, "the run locator was retired")
			require.Greater(t, sealAttempts(rig, sealConsumer), attempts, "the consumer is attempted again")
			require.Equal(t, providerAttempts, sealAttempts(rig, sealProvider), "the completed provider is not attempted again")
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
	require.Len(t, tags, len(shape.packages))
	retained := journalRetainedRun(t, rig)
	lock := sealRestoreRunLock(t, retained)
	ledger := sealLedgerTip(t, rig)
	tag := tags[0]
	tagRef := "refs/tags/" + tag
	tagOID := strings.TrimSpace(rig.repo.Git("rev-parse", tagRef))
	rig.repo.Git("update-ref", "-d", tagRef, tagOID)

	refused := rig.release()

	require.Equal(t, 1, refused.Code, "stdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
	journalRequireRefusal(t, refused.Stdout, "retained local tag "+tag+" differs from signed effect")
	require.Contains(t, refused.Stdout, sealAbortedFinalityMessage, "the aborted seal passed before the tag check")
	active, err := os.ReadFile(retained.locator)
	require.NoError(t, err)
	require.Equal(t, retained.id, string(active))
	require.Equal(t, lock, lockObject(t, rig.origin), "unverified native evidence keeps the old lock")
	require.Equal(t, ledger, sealLedgerTip(t, rig))
	require.Equal(t, builds, len(rig.runs()), "the refused release built nothing")
	require.Empty(t, executionReleasedPackages(refused), "the refused release published nothing")
	require.NotContains(t, rig.repo.TagList(), tag, "a missing native record must stay missing")
	rig.repo.Git("update-ref", tagRef, tagOID)

	second := rig.release()

	require.Equal(t, 0, second.Code, "the completed run is retired\nstdout:\n%s\nstderr:\n%s",
		second.Stdout, second.Stderr)
	require.NotContains(t, second.Stdout+second.Stderr, restartUnsealedRunError)
	require.Contains(t, second.Stdout, sealAbortedFinalityMessage)
	_, err = os.Stat(retained.locator)
	require.ErrorIs(t, err, os.ErrNotExist, "the run locator was retired")
	require.False(t, remoteHoldsLock(t, rig.origin), "verified native evidence permits the exact old lock to be returned")
	require.Equal(t, builds, len(rig.runs()), sealRetiredBuilds)
	require.ElementsMatch(t, tags, rig.repo.TagList(), "retiring the run published nothing")
}

func sealRestoreRunLock(t *testing.T, run journalRun) string {
	t.Helper()
	var saved struct {
		PreparedLocks map[string]struct {
			Object string `json:"object"`
		} `json:"preparedLocks"`
	}
	require.NoError(t, json.Unmarshal(run.original, &saved))
	require.Len(t, saved.PreparedLocks, 1)
	for _, lock := range saved.PreparedLocks {
		require.NotEmpty(t, lock.Object)
		bareGit(t, run.rig.origin, "update-ref", "refs/tags/"+lockTag, lock.Object)
	}
	return lockObject(t, run.rig.origin)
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

// TestExecutionUnsealedRunRefusalNamesTheUnsettledPublication: a
// compilation release whose consumer's publish command fails cannot know
// whether the destination took the upload, so it reports E228, keeps its
// release lock and run locator, and leaves its run unsealed. The next release
// from the same checkout refuses before it starts any task. The refusal names
// the absent seal, the publication's unknown outcome, and the guide.
func TestExecutionUnsealedRunRefusalNamesTheUnsettledPublication(t *testing.T) {
	skipDistributedModeOnWindows(t)
	t.Run("unknown publication outcome", sealRefusesUnsettledPublication)
	t.Run("aborted seal with incomplete finality", sealRefusesIncompleteAbortedRun)
}

func sealRefusesUnsettledPublication(t *testing.T) {
	t.Helper()
	rig := newSealRig(t, sealShape{packages: []string{sealProvider, sealConsumer},
		deps:  []models.DependencyConfig{{Consumer: sealConsumer, Provider: sealProvider}},
		nodes: []string{executionNode}, build: models.RunOnlyWorker, publishFails: sealConsumer})
	node := rig.startWorker(executionWorkerConfig(rig.mailbox,
		func(settings *models.ExecutionConfig) { settings.Concurrency = models.Int(sealNodeCapacity) }), 0)
	defer stopAll(t, []*executionWorker{node})
	first := rig.release()
	require.Equal(t, 1, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	require.Contains(t, first.Stdout+first.Stderr, sealUnsettledCode)
	kind, _ := sealLedgerHead(t, rig)
	require.Equal(t, sealStopping, kind, "the publish claim prevents a seal after stopping")
	locator := filepath.Join(restartReturnRuns(rig), restartActiveRunName)
	priorRun, err := os.ReadFile(locator)
	require.NoError(t, err, "the run locator is kept for the operator")
	require.NotEmpty(t, priorRun)
	lock := lockObject(t, rig.origin)
	ledger := sealLedgerTip(t, rig)
	runs := rig.runs()
	tags := rig.repo.TagList()

	second := rig.release()

	require.NotEqual(t, 0, second.Code, "stdout:\n%s\nstderr:\n%s", second.Stdout, second.Stderr)
	for _, part := range []string{restartUnsealedRunError, strings.TrimSpace(string(priorRun)) + sealMissingSignedSeal,
		sealConsumerPublication, sealRemedyExclusion, sealRemedyGuide} {
		journalRequireRefusal(t, second.Stdout, part)
	}
	retainedRun, err := os.ReadFile(locator)
	require.NoError(t, err)
	require.Equal(t, priorRun, retainedRun, "the same run locator stays for the operator")
	require.Equal(t, lock, lockObject(t, rig.origin), "the exact remote lock is retained")
	require.Equal(t, ledger, sealLedgerTip(t, rig), "the stopped ledger is untouched")
	require.Equal(t, runs, rig.runs(), "no build or publish command ran again")
	require.Empty(t, executionReleasedPackages(second), "nothing is released")
	require.ElementsMatch(t, tags, rig.repo.TagList(), "nothing is tagged")
}

func sealRefusesIncompleteAbortedRun(t *testing.T) {
	t.Helper()
	publicKey, _ := executionLateJoinIdentity(t)
	rig := newExecutionPlacementRig(t, []string{sealSoloPackage},
		func(*harness.Repo) string { return executionRecordingScript }, func(cfg *models.File) {
			cfg.Execution.Workers[0].LateJoin = true
			cfg.Execution.Workers[0].IdentityPublicKey = publicKey
			cfg.Execution.Timeouts.Admission = lateJoinExpirySeconds
			cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		})
	first := rig.release()
	require.Equal(t, 1, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	kind, aborted := sealLedgerHead(t, rig)
	require.Equal(t, sealKind, kind)
	require.True(t, aborted, "the worker-only build reached its admission deadline without a claim")
	require.True(t, slices.ContainsFunc(executionLateJoinLedgerEvents(t, rig.mailbox), func(event executionLateJoinLedgerEvent) bool {
		return event.Kind == sealNoClaimExpired && event.Package == sealSoloPackage
	}), "the ledger records the worker-only build's admission deadline")
	retained := journalRetainedRun(t, rig)
	lock := sealRestoreRunLock(t, retained)
	ledger := sealLedgerTip(t, rig)

	refused := rig.release()

	require.Equal(t, 1, refused.Code, "stdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
	journalRequireRefusal(t, refused.Stdout, restartUnsealedRunError)
	journalRequireRefusal(t, refused.Stdout, retained.id+" "+sealAbortedIncomplete)
	require.NotContains(t, refused.Stdout+refused.Stderr, sealUnsettledCode, "no publication claim was accepted")
	active, err := os.ReadFile(retained.locator)
	require.NoError(t, err)
	require.Equal(t, retained.id, string(active))
	require.Equal(t, lock, lockObject(t, rig.origin))
	require.Equal(t, ledger, sealLedgerTip(t, rig))
	require.Empty(t, rig.runs(), "no build ran")
	require.Empty(t, rig.repo.TagList(), "no package was tagged")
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
	head := sealLedgerTip(t, rig)
	var record struct {
		Event struct {
			Kind    string `json:"kind"`
			Aborted bool   `json:"aborted"`
		} `json:"event"`
	}
	require.NoError(t, json.Unmarshal([]byte(bareGit(t, rig.mailbox, "show", head+":"+sealLedgerFile)), &record))
	return record.Event.Kind, record.Event.Aborted
}

func sealLedgerTip(t *testing.T, rig *executionRig) string {
	t.Helper()
	refs := executionProtocolRefs(t, rig.mailbox, sealLedgerPrefix)
	require.Len(t, refs, 1, "one run wrote a ledger")
	return strings.TrimSpace(bareGit(t, rig.mailbox, "rev-parse", "refs/heads/"+refs[0]))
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
