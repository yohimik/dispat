// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	interpretedGraphMismatchError             = "execution: independently interpreted executable graph differs from signed bootstrap"
	interpretedTaskMissingErrorFormat         = "execution: interpreted task %q has no independently derived executable template"
	interpretedCommandUnsupportedErrorFormat  = "execution: pinned command %q cannot be interpreted"
	interpretedModeName                       = string(execution.DistributionInterpretation)
	interpretedGraphDigestMismatchErrorFormat = "%s: run %s derived graph digest %s, the signed bootstrap names %s (%s)"
)

type interpretedPlan struct {
	App                  *App
	Plan                 *plan.Plan
	Tasks                []execution.ChoreographyTaskSpec
	Templates            []execution.ChoreographyCompiledTemplate
	Packages             []execution.ChoreographyPackagePolicy
	SemanticGraphDigest  string
	OutcomePolicy        execution.ChoreographyOutcomePolicyx
	Contexts             map[string]execution.ChoreographyBindingOutputContext
	OutcomePackages      map[string][]string
	InputPackages        map[string][]string
	Accumulate           func(string, map[string][]plan.Output, []plan.Output) ([]plan.Output, error)
	PrepareRequest       func(string, execution.ChoreographyVerifiedBindingState) (release.StageRequest, error)
	Sweep                bool
	IncludeFailedExports bool
	Close                func() error
	Dir                  string
}

func (a *App) interpretedRunPlanner(node string, signer *execution.Signer) execution.PrepareInterpretedRun {
	return a.openInterpretedRun(interpretedRunOpening{Node: node, Signer: signer,
		Source: a.recomputeInterpretedPlan, IsMaterialized: interpretedPlanMaterialized})
}

// interpretedRunPlannerAhead is interpretedRunPlanner for a serving node that
// starts deriving a sweep's plan when it answers the run's probe: the join
// uses that derivation when it was started from the bootstrap the join
// verified, and derives the plan itself otherwise.
func (a *App) interpretedRunPlannerAhead(node string, signer *execution.Signer,
	ahead *interpretedPlansAhead) execution.PrepareInterpretedRun {
	return a.openInterpretedRun(interpretedRunOpening{Node: node, Signer: signer,
		Source: func(ctx context.Context, options execution.InterpretedRunOptions) (*interpretedPlan, error) {
			private, err := ahead.take(ctx, options)
			if err != nil {
				return nil, err
			}
			if private == nil {
				return a.recomputeInterpretedPlan(ctx, options)
			}
			return finishInterpretedSweep(private, options)
		}, IsMaterialized: interpretedPlanMaterialized})
}

// A peer derives the plan from a new private checkout; the first node's
// picker uses the plan it already derived from the pinned materialization.
const (
	interpretedPlanMaterialized = true
	interpretedPlanHeld         = false
)

// heldInterpretedPlan builds a run's interpreted plan from a plan this
// process already holds rather than from a new private checkout.
type heldInterpretedPlan func(execution.InterpretedRunOptions) (*interpretedPlan, error)

// heldInterpretedRunPlanner serves the first node's own picker. §28.3 asks
// every node to compute the plan and graph from the identical pinned
// envelope, and the first node already did that once, from the pinned
// materialization, before it signed the bootstrap. Deriving it a second time
// in the same process from the same bytes adds no independence, so the
// picker reuses that plan. The ready frames are still derived from it and
// every digest is still compared with the signed carrier.
func (a *App) heldInterpretedRunPlanner(node string, signer *execution.Signer,
	held heldInterpretedPlan) execution.PrepareInterpretedRun {
	return a.openInterpretedRun(interpretedRunOpening{Node: node, Signer: signer,
		Source: func(_ context.Context, options execution.InterpretedRunOptions) (*interpretedPlan, error) {
			return held(options)
		}, IsMaterialized: interpretedPlanHeld})
}

// holdReleasePlan offers the first node's own release plan and compiled graph
// to its picker.
func (a *App) holdReleasePlan(pl *plan.Plan, compiled *release.CompiledTaskGraph) heldInterpretedPlan {
	return func(options execution.InterpretedRunOptions) (*interpretedPlan, error) {
		result, err := buildInterpretedReleasePlan(&peerReleasePlan{app: a, plan: pl, compiled: compiled}, options)
		if err != nil {
			return nil, err
		}
		result.Close = closeHeldInterpretedPlan
		return result, nil
	}
}

// holdSweepPlan offers the first node's own sweep plan to its picker.
func (a *App) holdSweepPlan(work *scriptWork, covered []string, onError string) heldInterpretedPlan {
	return func(options execution.InterpretedRunOptions) (*interpretedPlan, error) {
		result, err := buildInterpretedSweepPlan(&peerSweepPlan{app: a, plan: work.pl, covered: covered,
			tasks: work.tasks, name: work.name, onError: onError}, options)
		if err != nil {
			return nil, err
		}
		result.Close = closeHeldInterpretedPlan
		return result, nil
	}
}

// closeHeldInterpretedPlan has nothing to remove: the first node closed the
// pinned materialization it planned from as soon as the plan was fixed.
func closeHeldInterpretedPlan() error {
	return nil
}

type interpretedPlanSource func(context.Context, execution.InterpretedRunOptions) (*interpretedPlan, error)

func (a *App) recomputeInterpretedPlan(ctx context.Context,
	options execution.InterpretedRunOptions) (*interpretedPlan, error) {
	selection, err := decodePinnedSelection(options.Bootstrap.PinnedInputs.Selection)
	if err != nil {
		return nil, err
	}
	switch selection.Command {
	case pinnedPlanningReleaseCommandName:
		return a.prepareInterpretedRelease(ctx, options)
	case pinnedPlanningRunCommandName:
		return a.prepareInterpretedSweep(ctx, options)
	default:
		return nil, fmt.Errorf(interpretedCommandUnsupportedErrorFormat, selection.Command)
	}
}

// interpretedRunOpening says where an interpreted run's plan comes from.
type interpretedRunOpening struct {
	Node           string
	Signer         *execution.Signer
	Source         interpretedPlanSource
	IsMaterialized bool
}

func (a *App) openInterpretedRun(opening interpretedRunOpening) execution.PrepareInterpretedRun {
	return func(ctx context.Context, options execution.InterpretedRunOptions) (_ *execution.InterpretedRun, err error) {
		started := time.Now()
		private, err := opening.Source(ctx, options)
		if err != nil {
			return nil, err
		}
		defer func() {
			if err != nil {
				err = errors.Join(err, private.Close())
			}
		}()
		run, err := a.openInterpretedFrames(ctx, interpretedFrameOptions{
			Run: options, Plan: private, Node: opening.Node, Signer: opening.Signer})
		if err != nil {
			return nil, err
		}
		binding := options.Bootstrap.ChoreographyRunBinding
		logbridge.FromZerolog(a.log).Info(choreographyPlanDerivedMessage,
			logger.Str(execution.ChoreographyRunLogField, binding.Run),
			logger.Str(choreographyPlanDigestLogField, binding.PlanDigest),
			logger.Str(choreographyGraphDigestLogField, binding.GraphDigest),
			logger.Int(choreographyTasksLogField, len(run.Tasks)),
			logger.Bool(choreographyMaterializedLogField, opening.IsMaterialized),
			logger.Duration(execution.ChoreographyTookLogField, time.Since(started)),
		)
		return run, nil
	}
}

type interpretedFrameOptions struct {
	Run    execution.InterpretedRunOptions
	Plan   *interpretedPlan
	Node   string
	Signer *execution.Signer
}

func (a *App) openInterpretedFrames(ctx context.Context, options interpretedFrameOptions) (*execution.InterpretedRun, error) {
	run, private := options.Run, options.Plan
	bootstrap, binding := run.Bootstrap, run.Bootstrap.ChoreographyRunBinding
	digest, err := execution.DigestChoreographyLogicalGraph(execution.ChoreographyLogicalGraphInventory{
		Binding: binding, AlgorithmVersion: bootstrap.AlgorithmVersion,
		SemanticGraphDigest: private.SemanticGraphDigest, Tasks: private.Tasks,
		Templates: private.Templates, PackagePolicies: private.Packages})
	if err != nil {
		return nil, err
	}
	if bootstrap.Mode != interpretedModeName {
		return nil, execution.NewInterpretedMismatch(fmt.Errorf(interpretedGraphMismatchError))
	}
	if digest != binding.GraphDigest {
		return nil, execution.NewInterpretedMismatch(fmt.Errorf(interpretedGraphDigestMismatchErrorFormat,
			interpretedGraphMismatchError, binding.Run, digest, binding.GraphDigest, execution.CodeConfiguration))
	}
	if err := verifyRetainedChoreographyPolicy(retainedChoreographyPolicyOptions{
		RecomputedTasks: private.Tasks, SignedTasks: run.Carrier.Tasks,
		RecomputedPackages: private.Packages, SignedPackages: run.Carrier.PackagePolicies}); err != nil {
		return nil, execution.NewInterpretedMismatch(err)
	}
	limits := formatTransferLimits(private.App.cfg.Execution)
	store := &gitx.LocalGitx{Dir: run.ObjectStoreDir, Log: a.log}
	mailbox := execution.NewGitMailbox(bootstrap.CoordinationEndpoint, store, options.Signer, a.log)
	ledger, _, err := execution.ReadChoreographyLedgerRoot(ctx, mailbox, binding, run.BootstrapOID)
	if err != nil {
		return nil, err
	}
	feed, err := execution.OpenRetainedChoreographyFeed(ctx, execution.RetainedChoreographyFeedOptions{
		Mailbox: mailbox, Binding: binding, BootstrapOID: run.BootstrapOID,
		MaxDocumentBytes: limits.MaxManifestBytes, MaxTagBytes: limits.MaxPackBytes})
	if err != nil {
		return nil, err
	}
	cache, err := execution.NewChoreographyBindingCache(execution.ChoreographyBindingCacheOptions{
		Binding: binding, LedgerRootOID: ledger.OID, Reader: feed, Mailbox: mailbox,
		MaxDocumentBytes: limits.MaxManifestBytes, Tasks: private.Tasks,
		OutputContexts: private.Contexts, OutcomePackagesByTask: private.OutcomePackages,
		InputPackagesByTask: private.InputPackages, Accumulate: private.Accumulate,
		IncludeFailedExports: private.IncludeFailedExports})
	if err != nil {
		return nil, err
	}
	templates := make(map[string]execution.ChoreographyCompiledTemplate, len(private.Templates))
	for _, template := range private.Templates {
		templates[template.Task] = template
	}
	return &execution.InterpretedRun{
		Binding: binding, SemanticGraphDigest: private.SemanticGraphDigest,
		Tasks: private.Tasks, OutcomePolicy: private.OutcomePolicy, Close: private.Close, Dir: private.Dir,
		IsReadyFrameReusable: private.Sweep,
		PrepareReady: func(ctx context.Context, input execution.InterpretedReadyInput) (execution.InterpretedReadyFrame, error) {
			selected := input.Task
			template, found := templates[selected.Spec.Task]
			if !found {
				return execution.InterpretedReadyFrame{}, fmt.Errorf(interpretedTaskMissingErrorFormat, selected.Spec.Task)
			}
			trace := execution.NewReadyFrameStepTrace(a.log, binding.Run, selected.Spec.Task)
			started := time.Now()
			state, err := cache.State(ctx, selected.Spec.Task)
			if err != nil {
				return execution.InterpretedReadyFrame{}, err
			}
			trace.Finish(execution.ReadyFrameStepFeedState, started)
			started = time.Now()
			request, err := private.PrepareRequest(selected.Spec.Task, state)
			if err != nil {
				return execution.InterpretedReadyFrame{}, err
			}
			trace.Finish(execution.ReadyFrameStepStageRequest, started)
			started = time.Now()
			// A sweep leaf has its own policy key, but reads the actual package closure.
			pkg, _, _ := execution.SweepMember(selected.Spec)
			bindings, err := execution.ResolveInterpretedChoreographyBindings(ctx, execution.ChoreographyInterpretedBindingOptions{
				Request: request, PreparedOID: state.PreparedInputOID, State: state,
				Sources:        private.App.resolveInputSources(private.Plan)(pkg),
				InputProviders: private.App.resolveOutputProviders(private.Plan)(pkg),
				Mailbox:        mailbox, Store: store, Binding: binding, GraphRootOID: run.GraphRootOID,
				TemplateDigest: selected.Spec.TemplateDigest, MaxBytes: limits.MaxManifestBytes, Sweep: private.Sweep,
				Trace: trace, IsPinned: selected.Spec.IsInputIdentityPinned(),
				PinnedRepositories: bootstrap.PinnedInputs.Repositories})
			if err != nil {
				return execution.InterpretedReadyFrame{}, err
			}
			trace.Finish(execution.ReadyFrameStepBindings, started)
			started = time.Now()
			assignment, err := execution.BindChoreographyCompiledTemplate(execution.ChoreographyTemplateBindingOptions{
				BootstrapProtocol: bootstrap.Protocol, Template: template, Bindings: bindings, BootstrapOID: run.BootstrapOID, GraphDigest: binding.GraphDigest,
				Header: execution.Header{Protocol: execution.ChoreographyProtocolVersion,
					Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
					Task: selected.Spec.Task, Kind: selected.Spec.Kind, Node: options.Node, Attempt: selected.Attempt,
					Branch: execution.FormatChoreographyTaskBranch(binding.Run, selected.Spec.Task)}})
			if err != nil {
				return execution.InterpretedReadyFrame{}, err
			}
			assignment.GraphRootOID, assignment.InputsDigest = run.GraphRootOID, input.InputsDigest
			trace.Finish(execution.ReadyFrameStepTemplate, started)
			return execution.InterpretedReadyFrame{Assignment: assignment, Bindings: bindings}, nil
		},
	}, nil
}

func interpretedPlanningOptions(options execution.InterpretedRunOptions) peerReleasePlanningOptions {
	sources := make(map[string]string, len(options.Bootstrap.PinnedInputs.Repositories))
	for _, source := range options.Bootstrap.PinnedInputs.Repositories {
		sources[source.Name] = options.ObjectStoreDir
	}
	planning := peerReleasePlanningOptions{Inputs: options.Bootstrap.PinnedInputs,
		Binding: options.Bootstrap.ChoreographyRunBinding, SourceDirs: sources,
		SemanticGraphDigest: options.Carrier.SemanticGraphDigest}
	if options.CheckoutDir != pinnedPlanningAbsentText {
		planning.CheckoutDir, planning.CheckoutPattern = options.CheckoutDir, options.FormatCheckoutPattern()
	}
	return planning
}
