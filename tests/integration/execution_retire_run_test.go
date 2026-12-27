// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	retireRunTag         = "core@0.1.0"
	retireRunProofName   = "retirement.json"
	retireRunBinaryEnv   = "DISPAT_IT_RC19_BINARY"
	retireRunPeerVersion = "1.11.0-rc.19"
	retireRunReceiptRef  = "refs/dispat/retirement-locks/"
	retireRunLockRef     = "refs/tags/" + lockTag
	retireRunLockPush    = "*push* :" + retireRunLockRef + " *"
	retireRunLockRead    = "*ls-remote*" + retireRunReceiptRef + "*"
	retireRunSealHook    = `#!/bin/sh
set -eu
while read -r old new ref; do
  case "$ref" in
    refs/heads/dispat-ledger-*)
      if git show "$new:dispat/choreography-ledger.json" | grep -q '"kind":"run-sealed"'; then
        printf 'retirement fixture refused the seal\n' >&2
        exit 1
      fi ;;
  esac
done
`
)

// Refusing only the final seal leaves the actual signed fence and preceding
// work in the canonical mailbox. No signed document or retained journal is edited.
func refuseRetirementFixtureSeal(t *testing.T, mailbox string) func() {
	t.Helper()
	hook := filepath.Join(mailbox, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte(retireRunSealHook), 0o755))
	return func() { require.NoError(t, os.Remove(hook)) }
}

func stoppedRetirementRun(t *testing.T, rig *executionRig) journalRun {
	t.Helper()
	locator := filepath.Join(restartReturnRuns(rig), restartActiveRunName)
	content, err := os.ReadFile(locator)
	require.NoError(t, err, "the stopped checkout retains its original locator")
	run := strings.TrimSpace(string(content))
	require.Len(t, run, sealRunIDLength)
	identity := filepath.Join(filepath.Dir(locator), run, "identity.json")
	document, err := os.ReadFile(identity)
	require.NoError(t, err)
	events := executionLateJoinLedgerEvents(t, rig.mailbox)
	require.True(t, slices.ContainsFunc(events, func(event executionLateJoinLedgerEvent) bool {
		return event.Kind == sealStopping
	}), "the old ledger holds a signed stop")
	require.False(t, slices.ContainsFunc(events, func(event executionLateJoinLedgerEvent) bool {
		return event.Kind == sealKind
	}), "the old ledger never acquired a seal")
	return journalRun{t: t, rig: rig, locator: locator, id: run, identity: identity, original: document}
}

func retireStoppedRun(run journalRun, env ...string) harness.RunResult {
	return run.rig.repo.CommandEnv(run.rig.env(env...), "recover", "retire-run", "--run", run.id)
}

// The binary variant actually accepts and settles a peer build. In the exact
// publication case the local and remote tags already name the same object.
func TestExecutionRetiresStoppedRunWithExactNativeRecord(t *testing.T) {
	t.Run("current-peer", func(t *testing.T) { retireExactRecord(t, "") })
	if older := os.Getenv(retireRunBinaryEnv); older != "" {
		t.Run("released-rc.19-peer", func(t *testing.T) { retireExactRecord(t, older) })
	}
}

func retireExactRecord(t *testing.T, older string) {
	t.Helper()
	rig := newExecutionRig(t, func(cfg *models.File) {
		retireRunRecordOnlyConfig(cfg)
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	})
	peer := startRetirementPeer(t, rig, older)
	peerStopped := false
	t.Cleanup(func() {
		if !peerStopped {
			peer.stop(t)
		}
	})
	allowSeal := refuseRetirementFixtureSeal(t, rig.mailbox)
	first := rig.release()
	allowSeal()
	require.NotEqual(t, 0, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	run := stoppedRetirementRun(t, rig)
	ledgerRef := "refs/heads/" + executionProtocolRefs(t, rig.mailbox, sealLedgerPrefix)[0]
	ledgerHead := sealLedgerTip(t, rig)
	placement := rig.nodesByPackage()
	require.Equal(t, executionNode, placement[sealSoloPackage], "the selected binary ran the build")
	builds := rig.runs()
	require.Len(t, builds, 1)
	require.Contains(t, rig.repo.TagList(), retireRunTag)
	tagRef := "refs/tags/" + retireRunTag
	tag := strings.TrimSpace(rig.repo.Git("rev-parse", tagRef))
	require.Equal(t, tag, strings.TrimSpace(bareGit(t, rig.origin, "rev-parse", tagRef)))
	require.True(t, remoteHoldsLock(t, rig.origin))
	peerStopped = true
	peer.stop(t)

	retired := retireStoppedRun(run)
	require.Equal(t, 0, retired.Code, "stdout:\n%s\nstderr:\n%s", retired.Stdout, retired.Stderr)
	require.NoFileExists(t, run.locator)
	require.False(t, remoteHoldsLock(t, rig.origin))
	require.Empty(t, executionPlannedVersions(t, rig), "the fresh plan accounts for the native tag")
	fresh := rig.release()
	require.Equal(t, 0, fresh.Code, "stdout:\n%s\nstderr:\n%s", fresh.Stdout, fresh.Stderr)
	require.Empty(t, executionReleasedPackages(fresh))
	require.Equal(t, builds, rig.runs())
	require.Equal(t, tag, strings.TrimSpace(rig.repo.Git("rev-parse", tagRef)))
	require.Equal(t, tag, strings.TrimSpace(bareGit(t, rig.origin, "rev-parse", tagRef)))
	require.Equal(t, ledgerHead, strings.TrimSpace(bareGit(t, rig.mailbox, "rev-parse", ledgerRef)))
}

func retireRunRecordOnlyConfig(cfg *models.File) {
	cfg.Commit = &models.CommitConfig{Enabled: models.Bool(false), Push: true}
	cfg.Scripts["build"] = models.Script{executionRecordingScript}
	space := cfg.Spaces["libs"]
	space.Flow = &models.SpaceFlowConfig{Build: []string{"build"}}
	cfg.Spaces["libs"] = space
	delete(cfg.Scripts, "publish")
}

func startRetirementPeer(t *testing.T, rig *executionRig, older string) *executionWorker {
	t.Helper()
	cfg := executionWorkerConfig(rig.mailbox)
	if older == "" {
		return rig.startWorker(cfg, 0)
	}
	version := rig.repo.CommandBin(older, "--version")
	require.Equal(t, 0, version.Code, "stdout:\n%s\nstderr:\n%s", version.Stdout, version.Stderr)
	require.Contains(t, strings.Fields(version.Stdout+version.Stderr), retireRunPeerVersion)
	root, state := writeNodeConfig(t, cfg), t.TempDir()
	env := append(executionNodeHomeEnv(t, state), executionSecretEnv+"="+executionSecret,
		executionBuildLogEnv+"="+rig.builds)
	proc := rig.repo.StartCommandBinEnv(older, env, "choreographer", "--root", root, "--state-dir", state,
		"--idle-timeout", fmt.Sprint(resolveWorkerIdleBackstop(0)))
	return &executionWorker{t: t, proc: proc, stateDir: state, root: root}
}

func TestExecutionRetiresStoppedRunWithNoNativeEffect(t *testing.T) {
	rig := newExecutionRig(t, func(cfg *models.File) {
		retireRunRecordOnlyConfig(cfg)
		cfg.RunOnly = placedOn(models.RunOnlyOrchestrator, models.RunOnlyOrchestrator)
		cfg.Scripts["build"] = append(cfg.Scripts["build"], `test "${DISPAT_IT_RETIRE_FAIL_BUILD:-}" != yes`)
	})
	peer := startRetirementPeer(t, rig, "")
	t.Cleanup(func() { peer.stop(t) })
	allowSeal := refuseRetirementFixtureSeal(t, rig.mailbox)
	first := rig.release("DISPAT_IT_RETIRE_FAIL_BUILD=yes")
	allowSeal()
	require.NotEqual(t, 0, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	run := stoppedRetirementRun(t, rig)
	ledgerRef := "refs/heads/" + executionProtocolRefs(t, rig.mailbox, sealLedgerPrefix)[0]
	ledgerHead := sealLedgerTip(t, rig)
	require.Empty(t, executionReleaseTags(rig))
	require.NotContains(t, bareGit(t, rig.origin, "tag"), retireRunTag)
	require.True(t, remoteHoldsLock(t, rig.origin))
	builds := rig.runs()
	require.Len(t, builds, 1)

	retired := retireStoppedRun(run)
	require.Equal(t, 0, retired.Code, "stdout:\n%s\nstderr:\n%s", retired.Stdout, retired.Stderr)
	require.NoFileExists(t, run.locator)
	require.False(t, remoteHoldsLock(t, rig.origin))
	require.Empty(t, executionReleaseTags(rig), "retirement creates no release record")
	require.Equal(t, builds, rig.runs(), "retirement runs no build")
	require.Equal(t, map[string]string{sealSoloPackage: "0.1.0"}, executionPlannedVersions(t, rig))
	fresh := rig.release()
	require.Equal(t, 0, fresh.Code, "stdout:\n%s\nstderr:\n%s", fresh.Stdout, fresh.Stderr)
	require.Equal(t, []string{sealSoloPackage}, executionReleasedPackages(fresh))
	require.Len(t, rig.runs(), 2)
	require.Contains(t, rig.repo.TagList(), retireRunTag)
	require.Equal(t, ledgerHead, strings.TrimSpace(bareGit(t, rig.mailbox, "rev-parse", ledgerRef)))
}

type retirementTestProof struct {
	Run        string `json:"run"`
	Generation string `json:"generation"`
	Action     string `json:"action"`
	Stage      string `json:"stage"`
	Evidence   struct {
		Head string `json:"head"`
	} `json:"evidence"`
	Locks []struct {
		Repository string `json:"repository"`
		Object     string `json:"object"`
	} `json:"locks"`
}

func readRetirementTestProof(t *testing.T, run journalRun) (retirementTestProof, []byte) {
	t.Helper()
	document, err := os.ReadFile(filepath.Join(filepath.Dir(run.identity), retireRunProofName))
	require.NoError(t, err)
	var proof retirementTestProof
	require.NoError(t, json.Unmarshal(document, &proof))
	require.Equal(t, run.id, proof.Run)
	require.NotEmpty(t, proof.Generation)
	require.Equal(t, sealLedgerTip(t, run.rig), proof.Evidence.Head)
	require.NotEmpty(t, proof.Action)
	return proof, document
}

func stoppedRetirementFleet(t *testing.T) (journalRun, [2]string) {
	t.Helper()
	const entry, neighbour = "api", "sdk"
	fleet := newChoreographyFleet(t, entry, neighbour)
	mailbox := executionMailbox(t)
	for _, name := range []string{entry, neighbour} {
		fleet.writeConfig(name, func(cfg *models.File) {
			cfg.Scripts["build"] = models.Script{executionRecordingScript, "exit 7"}
			cfg.Flow = &models.SpaceFlowConfig{Build: []string{"build"}}
			delete(cfg.Scripts, "publish")
			if name == entry {
				cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
					Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
					Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
				cfg.RunOnly = placedOn(models.RunOnlyOrchestrator, models.RunOnlyOrchestrator)
			}
		})
		fleet.peer(name).Commit("chore: configure the stopped-run retirement fixture")
		fleet.push(name)
	}
	fleet.link(entry, neighbour)
	first := fleet.peer(entry)
	rig := &executionRig{t: t, repo: first.Repo, origin: first.remote, mailbox: mailbox,
		returnURL: executionLoopbackReturnURL(t), firstHome: t.TempDir(), builds: filepath.Join(t.TempDir(), "builds.log")}
	peer := startRetirementPeer(t, rig, "")
	t.Cleanup(func() { peer.stop(t) })
	allowSeal := refuseRetirementFixtureSeal(t, rig.mailbox)
	result := rig.release(fileProtocolEnv()...)
	allowSeal()
	require.NotEqual(t, 0, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	run := stoppedRetirementRun(t, rig)
	origins := [2]string{rig.origin, fleet.peer(neighbour).remote}
	for _, origin := range origins {
		require.True(t, remoteHoldsLock(t, origin), "the bound release retains both repository locks")
	}
	return run, origins
}

func holdRetirementCommand(t *testing.T, run journalRun, fault *harness.GitFault,
	whileHeld func(*harness.Proc)) harness.RunResult {
	t.Helper()
	args := []string{"recover", "retire-run", "--run", run.id, "--root", run.rig.repo.Root}
	env := run.rig.env(append(fileProtocolEnv(), fault.Env()...)...)
	proc := run.rig.repo.StartCommandEnv(env, args...)
	var waited bool
	defer func() {
		if !waited {
			fault.Resume()
			_ = proc.Wait()
		}
	}()
	if !waitForRetirementFault(fault, 25*time.Second) {
		fault.Resume()
		waited = true
		res := proc.Wait()
		t.Fatalf("retirement did not reach the Git cut\nmatching commands:\n%s\nstdout:\n%s\nstderr:\n%s",
			fault.Record(), res.Stdout, res.Stderr)
	}
	whileHeld(proc)
	waited = true
	return proc.Wait()
}

func waitForRetirementFault(fault *harness.GitFault, limit time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	poll := time.NewTicker(20 * time.Millisecond)
	defer poll.Stop()
	for !fault.IsHeld() {
		select {
		case <-ctx.Done():
			return false
		case <-poll.C:
		}
	}
	return true
}

func crashRetirementCommand(t *testing.T, proc *harness.Proc, fault *harness.GitFault) {
	t.Helper()
	proc.Signal(os.Kill)
	held, err := os.FindProcess(fault.HeldPID())
	require.NoError(t, err)
	require.NoError(t, held.Kill())
}

func requireRetirementLockState(t *testing.T, run journalRun, origin, oldLock string, returned bool) {
	t.Helper()
	receipts := strings.Fields(bareGit(t, origin, "for-each-ref", "--format=%(objectname)", retireRunReceiptRef+run.id+"/"))
	if returned {
		require.False(t, remoteHoldsLock(t, origin))
		require.Equal(t, []string{oldLock}, receipts, "only the exact lock is recorded as returned")
		return
	}
	require.Equal(t, oldLock, lockObject(t, origin))
	require.Empty(t, receipts)
}

func requireActiveRetirementLocator(t *testing.T, run journalRun) {
	t.Helper()
	locator, err := os.ReadFile(run.locator)
	require.NoError(t, err)
	require.Equal(t, run.id, strings.TrimSpace(string(locator)))
}

func TestExecutionStoppedRunRetirementRecoversEachLockCut(t *testing.T) {
	run, origins := stoppedRetirementFleet(t)
	locks := [2]string{lockObject(t, origins[0]), lockObject(t, origins[1])}
	require.NoFileExists(t, filepath.Join(filepath.Dir(run.identity), retireRunProofName))
	var action string
	for _, step := range []struct {
		name          string
		fault         harness.GitFault
		returnedLocks int
	}{
		{"after-proof", harness.GitFault{Pattern: retireRunLockPush, Nth: 1, Hold: true}, 0},
		{"after-first-return", harness.GitFault{Pattern: retireRunLockPush, Nth: 2, Hold: true}, 1},
		{"after-second-return", harness.GitFault{Pattern: retireRunLockRead, ArmAfter: retireRunLockPush, Nth: 1, Hold: true}, 2},
	} {
		t.Run(step.name, func(t *testing.T) {
			fault := harness.NewGitFault(t, step.fault)
			cut := holdRetirementCommand(t, run, fault, func(proc *harness.Proc) {
				requireActiveRetirementLocator(t, run)
				proof, _ := readRetirementTestProof(t, run)
				if action == "" {
					action = proof.Action
				}
				require.Equal(t, action, proof.Action)
				require.Equal(t, "prepared", proof.Stage)
				require.Len(t, proof.Locks, len(locks))
				for i, lock := range locks {
					require.Equal(t, lock, proof.Locks[i].Object)
					requireRetirementLockState(t, run, origins[i], lock, i < step.returnedLocks)
				}
				crashRetirementCommand(t, proc, fault)
			})
			require.NotEqual(t, 0, cut.Code)
		})
		if t.Failed() {
			return
		}
	}
	retired := retireStoppedRun(run, fileProtocolEnv()...)
	require.Equal(t, 0, retired.Code, "stdout:\n%s\nstderr:\n%s", retired.Stdout, retired.Stderr)
	require.NoFileExists(t, run.locator)
	completed, document := readRetirementTestProof(t, run)
	require.Equal(t, action, completed.Action)
	require.Equal(t, "completed", completed.Stage)
	// The last acknowledgement can be lost after unlink. Restore exactly
	// the preceding proof stage while keeping the observed locator absent.
	var pending map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(document, &pending))
	pending["stage"] = json.RawMessage(`"ready"`)
	ready, err := json.Marshal(pending)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(run.identity), retireRunProofName), ready, sealOwnerOnly))
	ack := retireStoppedRun(run, fileProtocolEnv()...)
	require.Equal(t, 0, ack.Code, "stdout:\n%s\nstderr:\n%s", ack.Stdout, ack.Stderr)
	require.NoFileExists(t, run.locator)
	after, finalDocument := readRetirementTestProof(t, run)
	require.Equal(t, completed, after)
	require.Equal(t, document, finalDocument)
	for i, lock := range locks {
		requireRetirementLockState(t, run, origins[i], lock, true)
	}
}

func TestExecutionStoppedRunPreservesAReplacementLock(t *testing.T) {
	run, origins := stoppedRetirementFleet(t)
	firstLock, secondLock := lockObject(t, origins[0]), lockObject(t, origins[1])
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: retireRunLockPush, Nth: 2, Hold: true})
	var replacement string
	result := holdRetirementCommand(t, run, fault, func(*harness.Proc) {
		requireRetirementLockState(t, run, origins[0], firstLock, true)
		requireRetirementLockState(t, run, origins[1], secondLock, false)
		bareGit(t, origins[1], "-c", "user.name=other release", "-c", "user.email=other@dispat.test",
			"tag", "-f", "-a", lockTag, "-m", "held by the next run", harness.DefaultBranch)
		replacement = lockObject(t, origins[1])
		require.NotEqual(t, secondLock, replacement)
		fault.Resume()
	})
	require.NotEqual(t, 0, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	require.Contains(t, result.Stdout+result.Stderr, "was replaced")
	proof, _ := readRetirementTestProof(t, run)
	require.NotEmpty(t, proof.Action)
	requireActiveRetirementLocator(t, run)
	requireRetirementLockState(t, run, origins[0], firstLock, true)
	requireRetirementLockState(t, run, origins[1], replacement, false)

	repeat := retireStoppedRun(run, fileProtocolEnv()...)
	require.NotEqual(t, 0, repeat.Code)
	require.Contains(t, repeat.Stdout+repeat.Stderr, "was replaced")
	requireActiveRetirementLocator(t, run)
	requireRetirementLockState(t, run, origins[1], replacement, false)
	repeatedProof, _ := readRetirementTestProof(t, run)
	require.Equal(t, proof, repeatedProof)
}

func TestExecutionStoppedRunRetirementRefusesPendingPeerPickup(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "end-build")
	rig := newExecutionRig(t, func(cfg *models.File) {
		retireRunRecordOnlyConfig(cfg)
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Execution.Timeouts.Cancel = 2
		cfg.Scripts["build"] = append(cfg.Scripts["build"], fmt.Sprintf(
			`while test ! -f %q; do sleep .1; done`, gate))
	})
	peer := startRetirementPeer(t, rig, "")
	peerWaited := false
	t.Cleanup(func() {
		_ = os.WriteFile(gate, nil, sealOwnerOnly)
		if !peerWaited {
			peer.stop(t)
		}
	})
	allowSeal := refuseRetirementFixtureSeal(t, rig.mailbox)
	first := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	executionAwaitProbe(t, rig, executionNode)
	peer.proc.Signal(os.Kill)
	require.NoError(t, os.WriteFile(gate, nil, sealOwnerOnly))
	peerWaited = true
	require.NotEqual(t, 0, peer.proc.Wait().Code)
	first.Signal(os.Interrupt)
	result := first.Wait()
	allowSeal()
	require.NotEqual(t, 0, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	run := stoppedRetirementRun(t, rig)
	ledger := sealLedgerTip(t, rig)
	var claim executionLateJoinLedgerEvent
	events := executionLateJoinLedgerEvents(t, rig.mailbox)
	for _, event := range events {
		if event.Kind == executionLateJoinClaimKind && event.Node == executionNode {
			claim = event
		}
	}
	require.NotEmpty(t, claim.PickupID, "the crashed peer accepted a concrete pickup")
	for _, event := range events {
		if event.PickupID == claim.PickupID {
			require.NotContains(t, []string{"terminal", "retry-ready", pickupFailoverSettledKind}, event.Kind)
		}
	}
	lock := lockObject(t, rig.origin)
	res := retireStoppedRun(run)
	require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	for _, part := range []string{claim.PickupID, claim.Task, "has no exact terminal or fenced stop"} {
		require.Contains(t, res.Stdout+res.Stderr, part)
	}
	requireActiveRetirementLocator(t, run)
	require.Equal(t, ledger, sealLedgerTip(t, rig))
	requireRetirementLockState(t, run, rig.origin, lock, false)
	require.NoFileExists(t, filepath.Join(filepath.Dir(run.identity), retireRunProofName))
	require.Empty(t, executionReleaseTags(rig))
}

func TestExecutionStoppedRunRetirementRefusesHeldNativeSlot(t *testing.T) {
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.RunOnly = placedOn(models.RunOnlyOrchestrator, models.RunOnlyOrchestrator)
		cfg.Scripts["publish"] = models.Script{executionRecordingScript, "exit 7"}
	})
	peer := startRetirementPeer(t, rig, "")
	t.Cleanup(func() { peer.stop(t) })
	first := rig.release()
	require.NotEqual(t, 0, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	require.Contains(t, first.Stdout+first.Stderr, sealUnsettledCode)
	run := stoppedRetirementRun(t, rig)
	ledger := sealLedgerTip(t, rig)
	lease := readRetirementNativeLease(t, rig)
	require.Equal(t, run.id, lease.Intent.Run)
	claim, _ := retirementNativeFinality(t, run, lease)
	require.NotEmpty(t, claim, "the signed native claim names the held lease")
	lock := lockObject(t, rig.origin)
	res := retireStoppedRun(run)
	require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	for _, part := range []string{lease.Intent.Task, "publisher of core 0.1.0", "no authenticated exact artifact and request settlement"} {
		require.Contains(t, res.Stdout+res.Stderr, part)
	}
	requireActiveRetirementLocator(t, run)
	require.Equal(t, ledger, sealLedgerTip(t, rig))
	requireRetirementLockState(t, run, rig.origin, lock, false)
	require.NoFileExists(t, filepath.Join(filepath.Dir(run.identity), retireRunProofName))
	after, err := os.ReadFile(lease.path)
	require.NoError(t, err)
	require.Equal(t, lease.document, after, "the original capacity authority retains the exact lease")
	require.Empty(t, executionReleaseTags(rig))
}

type retirementTestLease struct {
	ID     string `json:"id"`
	Intent struct {
		Run            string          `json:"run"`
		Task           string          `json:"task"`
		NativeRecovery json.RawMessage `json:"nativeRecovery"`
	} `json:"intent"`
	path     string
	document []byte
}

func readRetirementNativeLease(t *testing.T, rig *executionRig) retirementTestLease {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(rig.firstHome, "config", "dispat", heldCapacityNodeStateDir, "*", "leases", "*.json"))
	require.NoError(t, err)
	require.Len(t, paths, 1, "one exact first-node lease is held")
	document, err := os.ReadFile(paths[0])
	require.NoError(t, err)
	lease := retirementTestLease{path: paths[0], document: document}
	require.NoError(t, json.Unmarshal(document, &lease))
	require.NotEmpty(t, lease.ID)
	require.NotEmpty(t, lease.Intent.NativeRecovery)
	return lease
}

func retirementNativeFinality(t *testing.T, run journalRun, lease retirementTestLease) (claimOID, terminalOID string) {
	t.Helper()
	chain := strings.Fields(bareGit(t, run.rig.mailbox, "rev-list", "--first-parent", sealLedgerTip(t, run.rig)))
	for _, oid := range chain {
		var row struct {
			Event *struct {
				Kind          string `json:"kind"`
				Task          string `json:"task"`
				TaskOID       string `json:"taskOid"`
				LeaseIntentID string `json:"leaseIntentId"`
				Succeeded     bool   `json:"succeeded"`
			} `json:"event"`
		}
		require.NoError(t, json.Unmarshal([]byte(bareGit(t, run.rig.mailbox, "show", oid+":"+sealLedgerFile)), &row))
		if row.Event == nil {
			break
		}
		if row.Event.Task != lease.Intent.Task {
			continue
		}
		if row.Event.Kind == executionLateJoinClaimKind && row.Event.LeaseIntentID == lease.ID {
			claimOID = row.Event.TaskOID
		}
		if row.Event.Kind == "terminal" && row.Event.Succeeded {
			terminalOID = row.Event.TaskOID
		}
	}
	return claimOID, terminalOID
}

func TestExecutionStoppedRunRetirementDisposesASettledNativeSlot(t *testing.T) {
	rig := newExecutionRig(t, func(cfg *models.File) {
		retireRunRecordOnlyConfig(cfg)
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	})
	peer := startRetirementPeer(t, rig, "")
	t.Cleanup(func() { peer.stop(t) })
	allowSeal := refuseRetirementFixtureSeal(t, rig.mailbox)
	tagWrite := harness.NewGitFault(t, harness.GitFault{Pattern: "* tag -a " + retireRunTag + " *", Nth: 1, Hold: true})
	first := rig.repo.StartReleaseEnv(rig.env(tagWrite.Env()...), "release", "--return-endpoint", rig.returnURL)
	firstWaited := false
	t.Cleanup(func() {
		if !firstWaited {
			tagWrite.Resume()
			_ = first.Wait()
		}
	})
	if !waitForRetirementFault(tagWrite, 25*time.Second) {
		tagWrite.Resume()
		firstWaited = true
		res := first.Wait()
		t.Fatalf("the first node did not reach native tag creation\nstdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	}
	lease := readRetirementNativeLease(t, rig)
	authority := filepath.Dir(filepath.Dir(lease.path))
	// Refuse the ordinary local settlement write after signed task finality.
	// The held lease, its authority and its signed claim all remain genuine.
	blocker := filepath.Join(authority, "settlements", filepath.Base(lease.path))
	require.NoError(t, os.Mkdir(blocker, 0o700))
	tagWrite.Resume()
	firstWaited = true
	res := first.Wait()
	allowSeal()
	require.NoError(t, os.Remove(blocker))
	require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.Contains(t, res.Stdout+res.Stderr, "settling local task "+lease.Intent.Task+" capacity")
	run := stoppedRetirementRun(t, rig)
	require.Equal(t, run.id, lease.Intent.Run)
	claim, terminal := retirementNativeFinality(t, run, lease)
	require.NotEmpty(t, claim, "the signed claim binds the exact capacity lease")
	require.NotEmpty(t, terminal, "the native record already reached a signed successful terminal")
	require.Equal(t, lease.document, readRetirementNativeLease(t, rig).document)
	lock := lockObject(t, rig.origin)
	gate := harness.NewGitFault(t, harness.GitFault{Pattern: retireRunLockPush, Nth: 1, Hold: true})
	retired := holdRetirementCommand(t, run, gate, func(*harness.Proc) {
		// Git has not yet been allowed to return exclusion. The original
		// authority must already contain the exact durable disposition.
		requireActiveRetirementLocator(t, run)
		requireRetirementLockState(t, run, rig.origin, lock, false)
		require.NoFileExists(t, lease.path)
		dispositions, err := filepath.Glob(filepath.Join(authority, "retired-leases", "*", filepath.Base(lease.path)))
		require.NoError(t, err)
		require.Len(t, dispositions, 1)
		document, err := os.ReadFile(dispositions[0])
		require.NoError(t, err)
		var disposition struct {
			Lease    json.RawMessage `json:"lease"`
			Claim    string          `json:"claim"`
			Evidence string          `json:"evidence"`
		}
		require.NoError(t, json.Unmarshal(document, &disposition))
		require.JSONEq(t, string(lease.document), string(disposition.Lease))
		require.Equal(t, claim, disposition.Claim)
		require.Equal(t, terminal, disposition.Evidence)
		gate.Resume()
	})
	require.Equal(t, 0, retired.Code, "stdout:\n%s\nstderr:\n%s", retired.Stdout, retired.Stderr)
	require.NoFileExists(t, run.locator)
	requireRetirementLockState(t, run, rig.origin, lock, true)
	require.Equal(t, []string{retireRunTag}, executionReleaseTags(rig))
}
