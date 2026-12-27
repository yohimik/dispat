// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	interpretedRecoveryBrokenWord       = "echo checked 'unfinished"
	interpretedRecoveryOtherPolicy      = `{}`
	interpretedRecoveryBootstrap        = "pinned-sweep-bootstrap"
	interpretedRecoveryNode             = "first"
	interpretedRecoveryTask             = "core:run"
	interpretedRecoveryPackage          = "core"
	interpretedRecoveryCapacity         = 1
	interpretedRecoveryAuthority        = "0123456789abcdef0123456789abcdef"
	interpretedRecoveryReturn           = "https://localhost:8383"
	interpretedRecoverySecret           = "local-interpreted-sweep"
	interpretedRecoveryPinLength        = 64
	interpretedRecoveryDuration         = 60
	interpretedRecoveryNextAttempt      = 2
	interpretedRecoveryScript           = "test"
	interpretedRecoveryCommand          = "echo checked"
	interpretedRecoveryAddedStep        = "echo a different step"
	interpretedRecoveryArgument         = "--check"
	interpretedRecoveryInputs           = "exact-inputs"
	interpretedRecoveryOtherGraph       = "other-sweep-graph"
	interpretedRecoveryMissingTask      = "unknown:run"
	interpretedRecoveryOffline          = ".offline"
	interpretedRecoveryOtherCmd         = "compute"
	interpretedRecoveryBrokenJSON       = "{"
	interpretedRecoveryConfig           = "dispat.json"
	interpretedRecoveryExecutionKey     = "execution"
	interpretedRecoveryDefaultExecution = `{"maxAttempts":1}`
	interpretedRecoveryConfigMode       = 0o644
)

func newInterpretedRecoveryFixture(t *testing.T) aheadFixture {
	t.Helper()
	f := newAheadFixture(t)
	configPath := filepath.Join(f.sweep.root, interpretedRecoveryConfig)
	raw, err := os.ReadFile(configPath)
	require.NoError(t, err)
	var document map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &document))
	document[interpretedRecoveryExecutionKey] = json.RawMessage(interpretedRecoveryDefaultExecution)
	raw, err = json.Marshal(document)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(configPath, raw, interpretedRecoveryConfigMode))
	settings, err := config.Load(configPath, nil)
	require.NoError(t, err)
	require.NotNil(t, settings.Execution)
	first := newTestApp(f.sweep.root, settings, zerolog.Nop())
	computed, err := first.computePlan(t.Context())
	require.NoError(t, err)
	f.sweep.binding.PlanDigest, err = first.calculatePlanDigest(t.Context(), computed, ReleaseOptions{})
	require.NoError(t, err)
	f.sweep.graphDigest, err = execution.DigestSweepTasks(f.sweep.binding.PlanDigest,
		interpretedRecoveryScript, []execution.ReservationTask{{Task: interpretedRecoveryTask,
			Kind: execution.KindRun, Placement: execution.ResolveStagePlacement(execution.StageBuild,
				computed.Releases[interpretedRecoveryPackage].Pkg.Space.RunOnly.ResolveBuild(), false)}})
	require.NoError(t, err)
	f.sweep.binding.GraphDigest = f.sweep.graphDigest
	store := &gitx.LocalGitx{Dir: f.sweep.root, Log: zerolog.Nop()}
	pinned, err := execution.CapturePinnedRunSources(t.Context(), execution.PinnedSourceCaptureOptions{
		Sources: []execution.Source{{Dir: f.sweep.root, Path: ".",
			Head: f.sweep.inputs.Repositories[0].PlannedHead}},
		OpenRepository: func(string) *gitx.LocalGitx { return store }, Store: store, Log: zerolog.Nop()})
	require.NoError(t, err)
	t.Cleanup(pinned.Close)
	f.sweep.inputs.Repositories = pinned.Repositories
	return f
}

func interpretedRecoveryOptions(t *testing.T, f aheadFixture) execution.InterpretedRunOptions {
	t.Helper()
	opts := f.joined(interpretedRecoveryBootstrap, f.sweep.graphDigest)
	opts.Bootstrap.Mode = interpretedModeName
	opts.Bootstrap.Protocol = execution.ChoreographyBootstrapProtocol(execution.DistributionInterpretation)
	opts.Bootstrap.AlgorithmVersion = execution.ChoreographyGraphAlgorithmVersion
	opts.Bootstrap.JoinPolicy.MaxAttempts = f.ahead.app.cfg.Execution.ResolveMaxAttempts()
	opts.Bootstrap.JoinPolicy.AdmissionDurationSeconds = interpretedRecoveryDuration
	opts.Roster = execution.ChoreographyRuntimeRoster{
		Nodes: []execution.ChoreographyRuntimeNode{{Name: interpretedRecoveryNode, First: true,
			AuthorityID: interpretedRecoveryAuthority, Capacity: interpretedRecoveryCapacity,
			Platform: runtime.GOOS + "/" + runtime.GOARCH}},
		Budgets: []execution.ChoreographyRuntimeBudget{{Name: execution.ChoreographyBudgetBuild,
			Capacity: f.ahead.app.cfg.BuildConcurrency}},
	}
	opts.Carrier.Templates = []execution.ChoreographyCompiledTemplate{{Task: interpretedRecoveryTask,
		Frame: &execution.AssignmentFrame{Commands: []string{
			script.AppendArgs(interpretedRecoveryCommand, []string{interpretedRecoveryArgument}),
		}}}}
	return opts
}

func TestInterpretedSweepRejectsPinnedDriftAndRemovesItsCheckout(t *testing.T) {
	f := newInterpretedRecoveryFixture(t)
	base := interpretedRecoveryOptions(t, f)
	rows := []struct {
		name     string
		change   func(*execution.InterpretedRunOptions)
		want     string
		mismatch bool
	}{
		{name: "malformed pinned selection", want: "unexpected EOF",
			change: func(o *execution.InterpretedRunOptions) {
				o.Bootstrap.PinnedInputs.Selection = []byte(interpretedRecoveryBrokenJSON)
			}},
		{name: "unknown pinned command", want: "cannot be interpreted",
			change: func(o *execution.InterpretedRunOptions) {
				var selected pinnedPlanningSelection
				require.NoError(t, json.Unmarshal(o.Bootstrap.PinnedInputs.Selection, &selected))
				selected.Command = interpretedRecoveryOtherCmd
				var err error
				o.Bootstrap.PinnedInputs.Selection, err = json.Marshal(selected)
				require.NoError(t, err)
			}},
		{name: "different signed sweep policy", want: pinnedPlanningPeerSweepPolicyMismatchErrorText, mismatch: true,
			change: func(o *execution.InterpretedRunOptions) {
				o.Bootstrap.PinnedInputs.Options = []byte(interpretedRecoveryOtherPolicy)
			}},
		{name: "different retry policy", want: interpretedRetryPolicyMismatchError, mismatch: true,
			change: func(o *execution.InterpretedRunOptions) {
				o.Bootstrap.JoinPolicy.MaxAttempts = interpretedRecoveryNextAttempt
			}},
		{name: "different signed budget", want: choreographyRetainedSweepBudgetMismatchErrorText,
			change: func(o *execution.InterpretedRunOptions) { o.Roster.Budgets = nil }},
		{name: "missing signed command", want: interpretedSweepMissingTemplate,
			change: func(o *execution.InterpretedRunOptions) {
				o.Carrier.Templates = []execution.ChoreographyCompiledTemplate{{Task: interpretedRecoveryTask}}
			}},
		{name: "different signed invocation", want: interpretedSweepArgumentsMismatch,
			change: func(o *execution.InterpretedRunOptions) {
				o.Carrier.Templates = []execution.ChoreographyCompiledTemplate{{Task: interpretedRecoveryTask,
					Frame: &execution.AssignmentFrame{Commands: []string{interpretedRecoveryAddedStep, interpretedRecoveryCommand}}}}
			}},
		{name: "incomplete signed argument quoting", want: interpretedSweepArgumentsMismatch,
			change: func(o *execution.InterpretedRunOptions) {
				o.Carrier.Templates = []execution.ChoreographyCompiledTemplate{{Task: interpretedRecoveryTask,
					Frame: &execution.AssignmentFrame{Commands: []string{interpretedRecoveryBrokenWord}}}}
			}},
		{name: "unsupported bootstrap protocol", want: "protocol",
			change: func(o *execution.InterpretedRunOptions) { o.Bootstrap.Protocol = 0 }},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			options := base
			row.change(&options)
			plan, err := f.ahead.app.recomputeInterpretedPlan(t.Context(), options)
			require.ErrorContains(t, err, row.want)
			require.Equal(t, row.mismatch, execution.IsInterpretedMismatch(err))
			require.Nil(t, plan)
			require.Zero(t, f.countCheckouts(t))
		})
	}

	result, err := f.ahead.app.recomputeInterpretedPlan(t.Context(), base)
	require.NoError(t, err)
	require.DirExists(t, result.Dir)
	request, err := result.PrepareRequest(interpretedRecoveryTask, execution.ChoreographyVerifiedBindingState{})
	require.NoError(t, err)
	require.Equal(t, []string{script.AppendArgs(interpretedRecoveryCommand, []string{interpretedRecoveryArgument})}, request.Frame.Commands)
	require.Equal(t, filepath.Join(result.Dir, "packages", interpretedRecoveryPackage), request.Dir)
	_, err = result.PrepareRequest(interpretedRecoveryMissingTask, execution.ChoreographyVerifiedBindingState{})
	require.ErrorContains(t, err, interpretedRecoveryMissingTask)
	_, err = result.Accumulate(interpretedRecoveryMissingTask, nil, nil)
	require.ErrorContains(t, err, "lacks a pinned release")
	require.NoError(t, result.Close())
	require.Zero(t, f.countCheckouts(t))
}

func TestHeldInterpretedSweepRejectsItsGraphBeforeExposingFrames(t *testing.T) {
	f := newInterpretedRecoveryFixture(t)
	options := interpretedRecoveryOptions(t, f)
	private, err := recomputePeerSweep(t.Context(), interpretedRecoveryPlanningOptions(f, options))
	require.NoError(t, err)
	defer func() { require.NoError(t, private.close()) }()
	work := &scriptWork{app: private.app, pl: private.plan, name: interpretedRecoveryScript, tasks: private.tasks}
	held := private.app.holdSweepPlan(work, private.covered, private.onError)
	options.Carrier.SemanticGraphDigest = interpretedRecoveryOtherGraph
	result, err := held(options)
	require.ErrorContains(t, err, pinnedPlanningPeerSweepGraphMismatchErrorText)
	require.True(t, execution.IsInterpretedMismatch(err))
	require.Nil(t, result)
	require.DirExists(t, private.inputs.root, "the owner of a held plan retains its checkout")
}

func interpretedRecoveryPlanningOptions(f aheadFixture, options execution.InterpretedRunOptions) peerReleasePlanningOptions {
	planning := interpretedPlanningOptions(options)
	planning.Clock, planning.Log = f.ahead.app.clk, f.ahead.app.log
	planning.MaxPackBytes = formatTransferLimits(f.ahead.app.cfg.Execution).MaxPackBytes
	return planning
}

type interpretedRecoveryRun struct {
	options     execution.InterpretedRunOptions
	coordinator *execution.Coordinator
	persist     *execution.GitChoreographyPersist
	signer      *execution.Signer
	work        *scriptWork
}

func publishInterpretedRecoveryRun(t *testing.T, f aheadFixture) interpretedRecoveryRun {
	t.Helper()
	ctx := t.Context()
	options := interpretedRecoveryOptions(t, f)
	derived, err := f.ahead.app.recomputeInterpretedPlan(ctx, options)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, derived.Close()) })
	log := zerolog.Nop()
	store := &gitx.LocalGitx{Dir: f.sweep.root, Log: log}
	endpoint := t.TempDir()
	fixtureGit(t, endpoint, "init", "--bare", "-q")
	signer, err := execution.NewSigner(interpretedRecoverySecret)
	require.NoError(t, err)
	local := execution.LocalNode{Name: interpretedRecoveryNode, AuthorityID: interpretedRecoveryAuthority, Capacity: interpretedRecoveryCapacity}
	limits := formatTransferLimits(f.ahead.app.cfg.Execution)
	binding := options.Bootstrap.ChoreographyRunBinding
	binding.GraphDigest, err = execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: options.Bootstrap.AlgorithmVersion, SemanticGraphDigest: derived.SemanticGraphDigest,
		Tasks: derived.Tasks, Templates: derived.Templates, PackagePolicies: derived.Packages})
	require.NoError(t, err)
	c := execution.NewCoordinator(binding.Run, binding.PlanDigest, binding.Generation, local, nil, nil,
		signer, execution.Timeouts{}, limits, log)
	c.Pool, c.GraphDigest = execution.NewPool(nil, nil, local, log), binding.GraphDigest
	c.Mode, c.AlgorithmVersion = interpretedModeName, options.Bootstrap.AlgorithmVersion
	c.ReturnEndpoint, c.ReturnCertSHA256 = interpretedRecoveryReturn, strings.Repeat("0", interpretedRecoveryPinLength)
	c.JoinPolicy = options.Bootstrap.JoinPolicy
	c.JoinPolicy.Authorized = []execution.ChoreographyAuthorizedNode{{Name: local.Name, CoordinationEndpoint: endpoint}}
	c.PinnedInputs = &options.Bootstrap.PinnedInputs
	c.PinnedSources = &execution.PinnedRunSources{Repositories: c.PinnedInputs.Repositories}
	mailbox := execution.NewGitMailbox(endpoint, store, signer, log)
	require.NoError(t, c.SetCanonicalChoreographyMailbox(endpoint, mailbox))
	require.NoError(t, c.PrepareChoreographyBootstrap(ctx, execution.CoordinatorBootstrapSources{SinceSourceDir: f.sweep.root}))
	initialized, err := c.InitializeChoreographyTasks(ctx, execution.ChoreographyInitialization{
		BootstrapOID: c.BootstrapOID, Tasks: derived.Tasks, Templates: derived.Templates,
		PackagePolicies: derived.Packages, SemanticGraphDigest: derived.SemanticGraphDigest, Budgets: options.Roster.Budgets})
	require.NoError(t, err)
	bootstrap, err := mailbox.ReadChoreographyBootstrap(ctx, c.BootstrapOID, limits.MaxManifestBytes, limits.MaxPackBytes)
	require.NoError(t, err)
	carrier, root, err := mailbox.ReadChoreographyGraphCarrier(ctx, binding, c.BootstrapOID, limits.MaxManifestBytes)
	require.NoError(t, err)
	require.Equal(t, c.GraphRootOID, root)
	persist, err := execution.NewGitChoreographyPersist(execution.GitChoreographyOptions{
		Binding: binding, Mailbox: mailbox, GraphRootOID: root, BootstrapOID: c.BootstrapOID,
		Ledger: initialized.Ledger, InitializationCompleteOID: initialized.InitializationCompleteOID,
		Tasks: initialized.Tasks, Templates: initialized.Templates,
		VerifyFirst: func(context.Context) error { return nil },
		VerifyResult: func(context.Context, execution.ChoreographyResultProposal, execution.Result, *gitx.LocalGitx) error {
			return nil
		},
		JoinPolicy: c.JoinPolicy, AlgorithmVersion: c.AlgorithmVersion, MaxPackBytes: limits.MaxPackBytes,
		BootstrapProtocol: c.BootstrapProtocol()})
	require.NoError(t, err)
	options.Bootstrap, options.Carrier, options.BootstrapOID, options.GraphRootOID = bootstrap, carrier, c.BootstrapOID, root
	options.CheckoutDir = t.TempDir()
	return interpretedRecoveryRun{options: options, coordinator: c, persist: persist, signer: signer,
		work: &scriptWork{app: derived.App, pl: derived.Plan, name: interpretedRecoveryScript, onError: OnErrorContinue}}
}

func TestInterpretedSweepReadyFramesRequireTheRetainedLedger(t *testing.T) {
	f := newInterpretedRecoveryFixture(t)
	signed := publishInterpretedRecoveryRun(t, f)
	options := signed.options
	open := f.ahead.app.interpretedRunPlanner(interpretedRecoveryNode, signed.signer)
	endpoint := signed.coordinator.CanonicalEndpoint

	wrongMode := options
	wrongMode.Bootstrap.Mode = string(execution.DistributionCompilation)
	run, err := open(t.Context(), wrongMode)
	require.ErrorContains(t, err, interpretedGraphMismatchError)
	require.True(t, execution.IsInterpretedMismatch(err))
	require.Nil(t, run)
	require.Empty(t, listInterpretedRecoveryCheckouts(t, options.CheckoutDir))

	different := options
	different.Carrier.Tasks = nil
	run, err = open(t.Context(), different)
	require.ErrorContains(t, err, retainedTaskPolicyCountError)
	require.True(t, execution.IsInterpretedMismatch(err))
	require.Nil(t, run)
	require.Empty(t, listInterpretedRecoveryCheckouts(t, options.CheckoutDir))

	offline := endpoint + interpretedRecoveryOffline
	require.NoError(t, os.Rename(endpoint, offline))
	run, err = open(t.Context(), options)
	require.NoError(t, os.Rename(offline, endpoint))
	require.ErrorContains(t, err, execution.FormatChoreographyLedgerBranch(options.Bootstrap.Run))
	require.Nil(t, run)
	require.Empty(t, listInterpretedRecoveryCheckouts(t, options.CheckoutDir))

	graphRef := "refs/heads/" + execution.FormatChoreographyGraphRootBranch(options.Bootstrap.Run)
	fixtureGit(t, endpoint, "update-ref", "-d", graphRef, options.GraphRootOID)
	run, err = open(t.Context(), options)
	fixtureGit(t, endpoint, "update-ref", graphRef, options.GraphRootOID)
	require.ErrorContains(t, err, "compiled graph root is absent")
	require.Nil(t, run)
	require.Empty(t, listInterpretedRecoveryCheckouts(t, options.CheckoutDir))

	run, err = open(t.Context(), options)
	require.NoError(t, err)
	defer func() { require.NoError(t, run.Close()) }()
	spec := options.Carrier.Tasks[0]
	selected := execution.InterpretedReadyInput{Task: execution.ChoreographyReadyTask{Spec: spec, Attempt: 1},
		InputsDigest: interpretedRecoveryInputs}
	unrecognized := selected
	unrecognized.Task.Spec.Task = interpretedRecoveryMissingTask
	_, err = run.PrepareReady(t.Context(), unrecognized)
	require.ErrorContains(t, err, "no independently derived executable template")
	require.ErrorContains(t, err, interpretedRecoveryMissingTask)

	require.NoError(t, os.Rename(endpoint, offline))
	_, err = run.PrepareReady(t.Context(), selected)
	require.NoError(t, os.Rename(offline, endpoint))
	require.ErrorContains(t, err, endpoint)

	frame, err := run.PrepareReady(t.Context(), selected)
	require.NoError(t, err)
	require.Equal(t, interpretedRecoveryInputs, frame.Assignment.InputsDigest)
	require.Equal(t, options.GraphRootOID, frame.Assignment.GraphRootOID)
	require.Equal(t, []string{script.AppendArgs(interpretedRecoveryCommand, []string{interpretedRecoveryArgument})},
		frame.Assignment.Frame.Commands)
	require.Equal(t, options.Bootstrap.PinnedInputs.Repositories[0].Snapshot, frame.Bindings.Repositories[0].Snapshot)
	wrongKind := selected
	wrongKind.Task.Spec.Kind = execution.KindBuild
	_, err = run.PrepareReady(t.Context(), wrongKind)
	require.ErrorContains(t, err, "template")
}

func listInterpretedRecoveryCheckouts(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	return files
}

func TestSweepBindingCacheChecksThePinnedTaskBeforeResolvingFrames(t *testing.T) {
	f := newInterpretedRecoveryFixture(t)
	signed := publishInterpretedRecoveryRun(t, f)
	options := sweepChoreographyBindingCacheOptions{Coordinator: signed.coordinator, Work: signed.work,
		Tasks: signed.options.Carrier.Tasks, Persist: signed.persist}
	resolve, err := f.ahead.app.newSweepChoreographyBindingCache(options)
	require.ErrorContains(t, err, missingSweepFramePolicyError)
	require.Nil(t, resolve)

	mailbox, err := signed.coordinator.ChoreographyMailbox()
	require.NoError(t, err)
	ledger, _, err := execution.ReadChoreographyLedgerRoot(t.Context(), mailbox,
		signed.options.Bootstrap.ChoreographyRunBinding, signed.options.BootstrapOID)
	require.NoError(t, err)
	options.LedgerRootOID = ledger.OID
	foreign := options
	foreign.Tasks = append([]execution.ChoreographyTaskSpec(nil), options.Tasks...)
	foreign.Tasks[0].Package = interpretedRecoveryMissingTask
	resolve, err = f.ahead.app.newSweepChoreographyBindingCache(foreign)
	require.ErrorContains(t, err, "has no pinned package")
	require.Nil(t, resolve)

	duplicates := options
	duplicates.Tasks = append(append([]execution.ChoreographyTaskSpec(nil), options.Tasks...), options.Tasks[0])
	resolve, err = f.ahead.app.newSweepChoreographyBindingCache(duplicates)
	require.ErrorContains(t, err, "repeats a logical task")
	require.Nil(t, resolve)

	resolve, err = f.ahead.app.newSweepChoreographyBindingCache(options)
	require.NoError(t, err)
	_, err = resolve(t.Context(), interpretedRecoveryMissingTask, interpretedRecoveryNode)
	require.ErrorContains(t, err, "is absent or virtual")
	_, err = sweepSignedVisibleRelease(sweepSignedVisibleReleaseOptions{
		Plan: &plan.Plan{}, Task: options.Tasks[0]})
	require.ErrorContains(t, err, "lacks a pinned release")
}
