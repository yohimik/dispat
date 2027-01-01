// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

type signedMemberResult struct {
	index      int
	outputs    []plan.Output
	err        error
	unresolved bool
}

func newSignedMemberResult(index int, outcome release.StageOutcome, runErr, settleErr error) signedMemberResult {
	result := signedMemberResult{
		index: index, outputs: outcome.Exports, err: runErr,
		unresolved: outcome.UnresolvedOffer || settleErr != nil,
	}
	if settleErr != nil {
		result.err = errors.Join(runErr, settleErr)
	} else if outcome.UnresolvedOffer && runErr == nil {
		result.err = errors.New("execution: script group member has no verified settlement")
	}
	return result
}

// All observers start together. Capacity is charged by accepted claims, not
// by observers waiting for signed finality. Once the group releases consumers,
// siblings still settle under the enclosing picker's lifetime.
func (w *scriptWork) runSignedScriptGroup(ctx context.Context, rel *plan.Release, members []model.ScriptMember) error {
	pkg := rel.Pkg.Name
	mode := w.scriptGroupSettle(rel)
	order := execution.NewSweepGroupOrder(pkg, len(members), mode)
	completed := make(chan signedMemberResult, len(members))
	tasks := make([]execution.SweepTask, len(members))
	for index, member := range members {
		leaf := *rel
		leaf.Outputs = slices.Clone(rel.Outputs)
		stage := groupStagePrefix + member.Name
		tasks[index] = execution.SweepTask{
			Request: release.StageRequest{
				TaskID: execution.SettledSweepMemberID(pkg, index, mode), Release: &leaf, Stage: stage,
				Frame:     release.StageFrame{Commands: script.AppendArgsToLast(member.Commands, w.args)},
				Env:       release.ComputedCommandEnv(w.pl, pkg, stage, w.wsVars),
				StaticEnv: rel.Pkg.Space.Env, Dir: rel.Pkg.Dir,
			},
			Script: member.Name, Roots: w.sweepRoots(member.Name), Order: order,
			ContinueOnError: mode != model.SettleAny && w.onError == OnErrorContinue,
		}
	}
	if w.signedGroupCtx != nil {
		ctx = w.signedGroupCtx
	}
	for index, task := range tasks {
		w.signedGroupDrain.Add(1)
		go func() {
			defer w.signedGroupDrain.Done()
			outcome, err := w.coordinator.Sweep(ctx, task)
			id := task.Request.TaskID
			status := release.PackageOutcome("")
			if err != nil {
				status = release.OutcomeFailed
			}
			var settleErr error
			if !outcome.UnresolvedOffer {
				settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), release.RecordTimeout)
				settleErr = w.coordinator.SettleChoreographyTask(settleCtx, id, status)
				cancel()
			}
			result := newSignedMemberResult(index, outcome, err, settleErr)
			if result.unresolved {
				w.signedGroupMu.Lock()
				w.signedGroupErr = errors.Join(w.signedGroupErr, result.err)
				w.signedGroupMu.Unlock()
			}
			err = result.err
			if err == nil {
				logbridge.FromZerolog(w.app.log).Info(groupMemberFinished,
					logger.Str(groupPackageField, pkg), logger.Str(groupMemberField, task.Script))
			} else if order.IsDecided() {
				logbridge.FromZerolog(w.app.log).Warn(groupMemberLateFailure,
					logger.Str(groupPackageField, pkg), logger.Str(groupMemberField, task.Script),
					logger.Err(err))
			}
			completed <- result
			order.Finish(id, err != nil)
		}()
	}
	return w.observeSignedGroup(rel, mode, members, completed, order)
}

// Only the resolving observer can refuse a group ticket. A later receipt
// fault belongs to the drain and cannot change an already observed result.
func (w *scriptWork) observeSignedGroup(rel *plan.Release, mode string, members []model.ScriptMember,
	completed <-chan signedMemberResult, order *execution.SweepGroupOrder) error {
	pkg := rel.Pkg.Name
	outputs := make([][]plan.Output, len(members))
	var firstErr error
	var failures []error
	for remaining := len(members); remaining > 0; remaining-- {
		next := <-completed
		if next.unresolved {
			order.RejectUnsettledPrefix()
			w.signedGroupMu.Lock()
			if w.signedGroupUnresolved == nil {
				w.signedGroupUnresolved = make(map[string]error)
			}
			w.signedGroupUnresolved[pkg] = next.err
			w.signedGroupMu.Unlock()
			return next.err
		}
		passed := next.err == nil
		if mode == model.SettleAny && !passed {
			if failures == nil {
				failures = make([]error, len(members))
			}
			failures[next.index] = fmt.Errorf(groupFailureFormat, members[next.index].Name, next.err)
		} else if passed || w.onError == OnErrorContinue {
			outputs[next.index] = next.outputs
		}
		if !groupResolved(mode, passed, remaining-1) {
			continue
		}
		firstErr = next.err
		if failures != nil {
			if passed {
				logbridge.FromZerolog(w.app.log).Warn(groupEarlierFailures,
					logger.Str(groupPackageField, pkg), logger.Err(errors.Join(failures...)))
			} else {
				firstErr = errors.Join(failures...)
			}
		}
		break
	}
	for _, values := range outputs {
		release.MergeOutputs(rel, values)
	}
	return firstErr
}

func (w *scriptWork) blockSweepTask(ctx context.Context, pkg, blocker string) error {
	members, err := w.covered[pkg].Pkg.Space.RunScriptGroup(w.name)
	if err != nil {
		return err
	}
	for index := range members {
		mode := w.scriptGroupSettle(w.covered[pkg])
		if err := w.coordinator.BlockChoreographyLocalTask(ctx, execution.SettledSweepMemberID(pkg, index, mode),
			blocker, release.OutcomeSkipped); err != nil {
			return err
		}
	}
	return w.coordinator.BlockChoreographyLocalTask(ctx, sweepTaskID(pkg), blocker, release.OutcomeSkipped)
}

// The package decision has a real native ticket, including its durable slot,
// receipt and recovery locator. It has no command or writable checkout.
func (w *scriptWork) settleSweepTask(ctx context.Context, pkg string, status release.PackageOutcome) error {
	if w.signedGroupState != nil {
		w.signedGroupMu.Lock()
		problem := w.signedGroupUnresolved[pkg]
		w.signedGroupMu.Unlock()
		if problem != nil {
			return problem
		}
	}
	id := sweepTaskID(pkg)
	c, a := w.coordinator, w.app
	members, err := w.covered[pkg].Pkg.Space.RunScriptGroup(w.name)
	if err != nil {
		return err
	}
	if len(members) == 0 || w.broker.IsInertCancelled(id) {
		return c.SettleChoreographyTask(ctx, id, status)
	}
	free, err := c.ReserveFirstLocalPool(ctx, id)
	if err != nil {
		return cancelStoppedChoreographyLocalTask(ctx, w.broker, id, err)
	}
	defer free()
	locator, err := c.NativeNodeSlotLocator(ctx, id)
	if err != nil {
		return err
	}
	lease, err := waitLocalSweepSlot(ctx, a.localNodeSlots, execution.NodeSlotIntent{
		Run: c.Run, Task: id, Attempt: choreographyInitialAttemptCount, Weight: 1, NativeRecovery: &locator,
	}, config.ResolveExecutionDurations(a.cfg.Execution).Task)
	if err != nil {
		return err
	}
	a.localTaskLeases.Store(id, lease)
	var ticket *execution.ChoreographyLocalTicket
	if err := a.retryChoreographyLocalClaim(ctx, choreographyLocalClaimRetryOptions{
		Coordinator: c, Broker: w.broker, TaskID: id,
		Claim: func(held execution.NodeSlotLease) error {
			var claimErr error
			ticket, claimErr = c.BeginChoreographyLocalTask(ctx, id, held)
			return claimErr
		},
	}); err != nil {
		return cancelStoppedChoreographyLocalTask(ctx, w.broker, id, err)
	}
	if err := ticket.Finish(ctx, status == "", status); err != nil {
		return err
	}
	value, _ := a.localTaskLeases.Load(id)
	current, valid := value.(execution.NodeSlotLease)
	if !valid || current.ID == "" {
		return fmt.Errorf(localTaskSettlementLeaseMissingError)
	}
	result := execution.StatusSucceeded
	if status != "" {
		result = execution.StatusFailed
	}
	if err := a.localNodeSlots.ReleaseLocalSettled(ctx, current.ID, execution.NodeSlotLocalCompletion{
		Run: c.Run, Task: id, Attempt: choreographyInitialAttemptCount, Status: result,
	}); err != nil {
		return err
	}
	a.localTaskLeases.Delete(id)
	return nil
}
