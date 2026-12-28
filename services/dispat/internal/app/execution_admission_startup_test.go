//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	admissionStartupSecretEnv           = "DISPAT_ADMISSION_STARTUP_FIXTURE"
	admissionStartupCore                = "core"
	admissionStartupSweep               = "build"
	admissionStartupLateNode            = "late-peer"
	admissionStartupOtherNode           = "another-peer"
	admissionStartupBadMode             = "obsolete-mode"
	admissionStartupConfigDir           = "config"
	admissionStartupBadImage            = "example.invalid/unit@invalid-digest"
	admissionStartupPhaseA              = "inert ref create"
	admissionStartupPhaseB              = "ledger and graph root create"
	admissionStartupHeads               = "refs/heads/"
	admissionStartupHookJournal         = "DISPAT_ADMISSION_STARTUP_JOURNAL"
	admissionStartupHookUpdates         = "refused-updates"
	admissionStartupHookLedger          = "journaled-ledger"
	admissionStartupHookHeads           = "heads-at-refusal"
	admissionStartupHookMode            = 0o700
	admissionStartupSlotIndex           = 0
	admissionStartupUpdateFieldCount    = 3
	admissionStartupUpdateOIDIndex      = 1
	admissionStartupUpdateRefIndex      = 2
	admissionStartupLedgerAbsentMessage = "the ledger create was refused and no ledger exists: the run's inert refs are deleted"
	admissionStartupRejectCreate        = `#!/bin/sh
set -eu
updates=$(cat)
while read -r old new ref; do
    case "$old" in
        *[!0]*) continue ;;
    esac
    case "$new" in
        *[!0]*) ;;
        *) continue ;;
    esac
    if [ "$ref" = "%s" ]; then
        printf '%%s\n' "$updates" >refused-updates
        git for-each-ref --format='%%(refname)' >heads-at-refusal
        sed -n 's/.*"ledgerRootOid":"\([0-9a-f]*\)".*/\1/p' "$DISPAT_ADMISSION_STARTUP_JOURNAL" >journaled-ledger
        printf 'fixture refused %s\n' >&2
        exit 1
    fi
done <<EOF
$updates
EOF
`
)

type admissionStartupFixture struct {
	app      *App
	plan     *plan.Plan
	compiled *release.CompiledTaskGraph
	remote   string
}

func newAdmissionStartupFixture(t *testing.T) admissionStartupFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, admissionStartupConfigDir))
	t.Setenv(admissionStartupSecretEnv, t.Name())
	a, selected, compiled := choreographySpecsErrorsFixture(t, "")
	remote := t.TempDir()
	fixtureGit(t, remote, "init", "--bare", "-q")
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	publicKey := key.Public().(ed25519.PublicKey)
	a.cfg.Execution = &public.ExecutionConfig{SecretEnv: admissionStartupSecretEnv,
		Concurrency: public.Int(choreographySpecsErrorsCapacity),
		Workers: []public.ExecutionWorkerConfig{{Name: admissionStartupLateNode, Endpoint: remote,
			LateJoin: true, IdentityPublicKey: base64.RawURLEncoding.EncodeToString(publicKey)}}}
	a.sender.Node = choreographySpecsErrorsFirst
	a.startExecutionRun()
	a.planDigest = reconcileRecoveryPlan
	a.plannedHeads = map[string]string{"": recordGit(t, a.root, "rev-parse", "HEAD")}
	return admissionStartupFixture{app: a, plan: selected, compiled: compiled, remote: remote}
}

func TestReleasePreflightRejectsUnboundStartupWithoutPublishingRefs(t *testing.T) {
	f := newAdmissionStartupFixture(t)
	ctx := t.Context()
	mode := string(execution.DistributionCompilation)
	request := releasePreflightRequest{mode: mode, plan: f.plan, compiled: f.compiled}
	check := func(request releasePreflightRequest, want string, hasCoordinator bool) {
		t.Helper()
		coordinator, err := f.app.preflightWorkers(ctx, request)
		require.ErrorContains(t, err, want)
		if hasCoordinator {
			require.NotNil(t, coordinator)
			require.Same(t, coordinator, f.app.coordinator)
			require.Empty(t, coordinator.BootstrapOID)
			require.Nil(t, coordinator.Pool)
			require.NoError(t, coordinator.Close(context.WithoutCancel(ctx)))
			f.app.coordinator = nil
		} else {
			require.Nil(t, coordinator)
			require.Nil(t, f.app.coordinator)
		}
		require.Empty(t, recordGit(t, f.remote, "for-each-ref"))
	}

	t.Setenv(admissionStartupSecretEnv, "")
	check(request, admissionStartupSecretEnv, false)
	require.Nil(t, f.app.localNodeSlots)
	t.Setenv(admissionStartupSecretEnv, t.Name())
	home, userConfig := os.Getenv("HOME"), os.Getenv("XDG_CONFIG_HOME")
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	check(request, "first-node shared task capacity cannot be established", false)
	require.Nil(t, f.app.localNodeSlots)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", userConfig)
	other := t.TempDir()
	f.app.cfg.Execution.Workers = append(f.app.cfg.Execution.Workers,
		public.ExecutionWorkerConfig{Name: admissionStartupOtherNode, Endpoint: other})
	check(request, "admission policy is invalid", false)
	f.app.cfg.Execution.Workers = f.app.cfg.Execution.Workers[:1]

	request.mode = admissionStartupBadMode
	check(request, "admission policy is invalid", true)
	request.mode = mode
	request.compiled = nil
	check(request, preflightMissingGraphErrorText, true)
	request.compiled = f.compiled

	pkg := f.plan.Releases[admissionStartupCore].Pkg
	originalRuntime := pkg.Space.Runtimes
	pkg.Space.Runtimes = &public.Runtimes{Stages: map[string]public.Runtime{
		execution.StageBuild: {Type: public.RuntimeDocker, Image: admissionStartupBadImage},
	}}
	check(request, "invalid Docker image reference", true)
	pkg.Space.Runtimes = originalRuntime

	request.plan = nil
	check(request, choreographyIncompleteReleaseInventoryErrorText, true)
	request.plan = f.plan
	check(request, preflightMissingReturnChannelErrorText, true)
	request.returnChannel = &runReturnChannel{gate: &runReturnGate{}}
	check(request, pinnedPlanningRunInputsAbsentErrorText, true)
	require.Nil(t, request.returnChannel.probe)
	require.Nil(t, f.app.returnJournal)
}

func TestSweepDispatchRefusesInvalidStartupBeforeInstallingItsBroker(t *testing.T) {
	f := newAdmissionStartupFixture(t)
	ctx := t.Context()
	mode := string(execution.DistributionCompilation)
	covered := []string{admissionStartupCore}
	work := &scriptWork{app: f.app, pl: f.plan, name: admissionStartupSweep, covered: f.plan.Releases}
	request := sweepDispatchRequest{work: work, mode: mode, covered: covered}
	check := func(want string, hasCoordinator bool) {
		t.Helper()
		coordinator, err := f.app.openSweepDispatch(ctx, request)
		require.ErrorContains(t, err, want)
		if hasCoordinator {
			require.NotNil(t, coordinator)
			require.Empty(t, coordinator.BootstrapOID)
			require.NoError(t, coordinator.Close(context.WithoutCancel(ctx)))
		} else {
			require.Nil(t, coordinator)
		}
		require.Nil(t, work.coordinator)
		require.Nil(t, work.broker)
		require.Empty(t, recordGit(t, f.remote, "for-each-ref"))
	}

	work.runtime = public.RuntimeDocker
	check(missingRuntimeImageError, false)
	require.Empty(t, work.tasks)
	work.runtime = ""
	f.app.planDigest = ""
	check("sweep graph lacks a pinned plan", false)
	f.app.planDigest = reconcileRecoveryPlan
	t.Setenv(admissionStartupSecretEnv, "")
	check(admissionStartupSecretEnv, false)
	t.Setenv(admissionStartupSecretEnv, t.Name())
	request.mode = admissionStartupBadMode
	check("admission policy is invalid", true)
	request.mode = mode
	work.pl = nil
	check(choreographyIncompleteSweepInventoryErrorText, true)
	work.pl = f.plan
	check(sweepMissingReturnChannelErrorText, true)
	request.returnChannel = &runReturnChannel{gate: &runReturnGate{}}
	check(pinnedPlanningRunInputsAbsentErrorText, true)
	require.Len(t, work.tasks, 1)
	require.Equal(t, admissionStartupCore+":"+execution.KindRun, work.tasks[0].Task)
	require.Nil(t, request.returnChannel.probe)
}

func TestReleaseOwnershipCancellationDoesNotPoisonTheNextCheck(t *testing.T) {
	f := newInputRecoveryFixture(t)
	ctx := t.Context()
	checks := 0
	f.app.ownership = execution.NewOwnershipGate(f.app.runID, func(context.Context) error {
		checks++
		return nil
	}, zerolog.Nop())
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, f.app.checkLockOwnership(cancelled, f.release), context.Canceled)
	require.Zero(t, checks)
	require.NoError(t, f.app.checkLockOwnership(ctx, f.release))
	require.Equal(t, 1, checks)
	require.NotContains(t, f.logs.String(), "publication withheld")
}

// Only refuse the transaction that creates the selected ref, leaving probes
// and leased cleanup to the real receive-pack. Retain the proposed transaction
// and its journal and remote state as observed inside the refused push.
func refuseAdmissionStartupCreate(t *testing.T, f admissionStartupFixture, branch, phase string) {
	t.Helper()
	journal := f.app.returnJournal
	t.Setenv(admissionStartupHookJournal, filepath.Join(journal.dir, firstRunJournalIdentityFileName))
	hook := filepath.Join(f.remote, "hooks", "pre-receive")
	script := fmt.Sprintf(admissionStartupRejectCreate, admissionStartupHeads+branch, phase)
	require.NoError(t, os.WriteFile(hook, []byte(script), admissionStartupHookMode))
}

func admissionStartupHookEvidence(t *testing.T, remote, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(remote, name))
	require.NoError(t, err)
	return strings.TrimSpace(string(data))
}

func admissionStartupRefusedUpdates(t *testing.T, remote string) map[string]string {
	t.Helper()
	updates := make(map[string]string)
	for _, line := range strings.Split(admissionStartupHookEvidence(t, remote, admissionStartupHookUpdates), "\n") {
		fields := strings.Fields(line)
		require.Len(t, fields, admissionStartupUpdateFieldCount)
		updates[fields[admissionStartupUpdateRefIndex]] = fields[admissionStartupUpdateOIDIndex]
	}
	return updates
}

func TestSweepDispatchLeavesItsSignedBootstrapInertWhenDispatchCannotOpen(t *testing.T) {
	for _, test := range []struct {
		name      string
		want      string
		refusal   string
		configure func(*testing.T, *admissionStartupFixture, *sweepDispatchRequest)
	}{
		{"unavailable planned platform", "the run would have nowhere to build it", "",
			func(_ *testing.T, f *admissionStartupFixture, _ *sweepDispatchRequest) {
				pkg := f.plan.Releases[admissionStartupCore].Pkg
				pkg.Space.RunOnly = &public.RunOnly{Build: public.RunOnlyBoth}
				pkg.Space.BuildPlatforms = []string{"windows/amd64"}
			}},
		{"output repository outside the dispatch closure", "source repository of extra is absent from its input closure", "",
			func(_ *testing.T, f *admissionStartupFixture, _ *sweepDispatchRequest) {
				f.plan.Releases["extra"] = &plan.Release{Pkg: &model.Package{
					Name: "extra", Repository: "foreign", Dir: filepath.Join(f.app.root, "extra"),
					Space: &model.Space{BuildOutputs: []string{dispatchCoverageOutput}}}}
			}},
		{"outcome policy incompatible with the fixed graph", choreographyIncompleteSweepOutcomePolicyErrorText, "",
			func(_ *testing.T, _ *admissionStartupFixture, request *sweepDispatchRequest) {
				request.onError = admissionStartupBadMode
			}},
		{admissionStartupPhaseA, "execution task branch initialization could not be established", admissionStartupPhaseA,
			func(t *testing.T, f *admissionStartupFixture, _ *sweepDispatchRequest) {
				task := admissionStartupCore + ":" + execution.KindRun
				refuseAdmissionStartupCreate(t, *f, execution.FormatChoreographyTaskBranch(f.app.runID, task), admissionStartupPhaseA)
			}},
		{admissionStartupPhaseB, "execution task branch initialization could not be established", admissionStartupPhaseB,
			func(t *testing.T, f *admissionStartupFixture, _ *sweepDispatchRequest) {
				refuseAdmissionStartupCreate(t, *f, execution.FormatChoreographyLedgerBranch(f.app.runID), admissionStartupPhaseB)
			}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newAdmissionStartupFixture(t)
			ctx := t.Context()
			a := f.app
			var startupLog bytes.Buffer
			a.log = zerolog.New(zerolog.SyncWriter(&startupLog))
			require.NoError(t, a.prepareFirstRunIdentity(ctx, runIdentityErrorsEndpoint, runIdentityErrorsListen))
			journal := a.returnJournal
			t.Cleanup(func() { require.NoError(t, journal.close()) })
			identity, err := journal.read()
			require.NoError(t, err)
			channel := &runReturnChannel{endpoint: identity.Endpoint, certPin: identity.CertPin, gate: &runReturnGate{}}
			t.Cleanup(func() { require.NoError(t, channel.close()) })
			covered := []string{admissionStartupCore}
			work := &scriptWork{app: a, pl: f.plan, name: admissionStartupSweep, covered: f.plan.Releases}
			pinned, err := execution.CapturePinnedRunSources(ctx, execution.PinnedSourceCaptureOptions{
				Sources: a.resolveInputSources(f.plan)(admissionStartupCore), OpenRepository: a.openRepository,
				Store: a.git, Log: zerolog.Nop()})
			require.NoError(t, err)
			t.Cleanup(pinned.Close)
			request := sweepDispatchRequest{work: work, mode: string(execution.DistributionCompilation),
				onError: OnErrorSkip, covered: covered, returnChannel: channel, pinnedSources: pinned}
			test.configure(t, &f, &request)
			selection, options, err := a.pinnedSweepDocuments(work.name, RunOptions{OnError: request.onError}, covered)
			require.NoError(t, err)
			request.pinnedInputs = &execution.PinnedRunInputs{Repositories: pinned.Repositories, Selection: selection, Options: options}
			c, dispatchErr := a.openSweepDispatch(ctx, request)
			require.NotNil(t, c)
			closeCoordinator := sync.OnceValue(func() error { return c.Close(context.WithoutCancel(ctx)) })
			t.Cleanup(func() { require.NoError(t, closeCoordinator()) })
			require.ErrorContains(t, dispatchErr, test.want)
			require.Nil(t, work.broker)
			require.Nil(t, work.coordinator)
			require.Empty(t, c.GraphRootOID)
			require.NotEmpty(t, c.BootstrapOID)
			require.NotNil(t, channel.probe)
			require.Equal(t, http.StatusNotFound, bootstrapCoverageReturnStatus(channel, bootstrapCoverageClaimPath))
			retained, err := journal.read()
			require.NoError(t, err)
			require.Equal(t, c.BootstrapOID, retained.BootstrapOID)
			require.Equal(t, c.Generation, retained.Generation)
			require.Equal(t, firstRunAdmissionInertState, retained.AdmissionState)

			ledger := admissionStartupHeads + execution.FormatChoreographyLedgerBranch(c.Run)
			graph := admissionStartupHeads + execution.FormatChoreographyGraphRootBranch(c.Run)
			task := admissionStartupCore + ":" + execution.KindRun
			inertRefs := []string{admissionStartupHeads + execution.FormatChoreographyTaskBranch(c.Run, task)}
			for _, node := range c.JoinPolicy.Authorized {
				inertRefs = append(inertRefs, admissionStartupHeads+execution.FormatSlotBranch(node.Name, c.Run, admissionStartupSlotIndex))
			}
			remoteHeads := recordGit(t, f.remote, "for-each-ref", "--format=%(refname)")
			switch test.refusal {
			case admissionStartupPhaseA:
				require.ErrorIs(t, dispatchErr, gitx.ErrRemoteRefused)
				updates := admissionStartupRefusedUpdates(t, f.remote)
				require.ElementsMatch(t, inertRefs, slices.Collect(maps.Keys(updates)))
				require.Empty(t, admissionStartupHookEvidence(t, f.remote, admissionStartupHookLedger))
				require.Empty(t, admissionStartupHookEvidence(t, f.remote, admissionStartupHookHeads))
				require.Empty(t, retained.LedgerRootOID)
				require.Empty(t, remoteHeads)
			case admissionStartupPhaseB:
				require.ErrorIs(t, dispatchErr, gitx.ErrRemoteRefused)
				updates := admissionStartupRefusedUpdates(t, f.remote)
				require.ElementsMatch(t, []string{ledger, graph}, slices.Collect(maps.Keys(updates)))
				require.NotEmpty(t, updates[graph])
				require.NotEmpty(t, retained.LedgerRootOID)
				require.Equal(t, updates[ledger], retained.LedgerRootOID)
				require.Equal(t, updates[ledger], admissionStartupHookEvidence(t, f.remote, admissionStartupHookLedger))
				require.True(t, a.choreographyRetained)
				require.ElementsMatch(t, inertRefs, strings.Fields(admissionStartupHookEvidence(t, f.remote, admissionStartupHookHeads)))
				require.ElementsMatch(t, inertRefs, strings.Fields(remoteHeads))
			default:
				require.Empty(t, retained.LedgerRootOID)
				require.Empty(t, remoteHeads)
			}
			require.NoError(t, closeCoordinator())
			if test.refusal == admissionStartupPhaseB {
				require.Contains(t, startupLog.String(), admissionStartupLedgerAbsentMessage)
			}
			require.Empty(t, recordGit(t, f.remote, "for-each-ref"))
		})
	}
}
