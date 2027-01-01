// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/filter"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

type peerSweepPlan struct {
	app     *App
	inputs  *planningMaterialization
	plan    *plan.Plan
	covered []string
	tasks   []execution.ReservationTask
	name    string
	onError string
}

func (p *peerSweepPlan) close() error {
	if p == nil {
		return nil
	}
	return p.inputs.close()
}

// recomputePeerSweep independently derives the same covered packages and task
// graph. The signed arguments hash is verified against the eventual task
// frame; raw argument values are not put into a Git carrier.
func recomputePeerSweep(ctx context.Context, options peerReleasePlanningOptions) (*peerSweepPlan, error) {
	if options.SemanticGraphDigest == pinnedPlanningAbsentText {
		return nil, fmt.Errorf(pinnedPlanningPeerSweepIdentityIncompleteErrorText)
	}
	private, graphDigest, err := derivePeerSweep(ctx, options)
	if err != nil {
		return nil, err
	}
	if err := private.checkSweepLayout(options.Binding.PlanDigest, graphDigest, options.SemanticGraphDigest); err != nil {
		return nil, errors.Join(err, private.close())
	}
	return private, nil
}

// A command line override applies to every grouped package. Derive only
// those three legal alternatives from the pinned selection, never from
// worker-provided tasks. The carrier signs the full resulting task graph.
func (p *peerSweepPlan) checkSweepLayout(planDigest, derived, signed string) error {
	if derived == signed || p == nil {
		return checkPeerSweepGraph(derived, signed)
	}
	original, err := execution.DigestSweepTasks(planDigest, p.name, p.tasks)
	if err != nil || original != derived {
		return checkPeerSweepGraph(derived, signed)
	}
	for _, mode := range []string{model.SettleAll, model.SettleAny, model.SettleRace} {
		candidate := slices.Clone(p.tasks)
		for index, task := range candidate {
			pkg, member, leaf := execution.SweepMember(execution.ChoreographyTaskSpec{
				Kind: task.Kind, Task: task.Task, Package: task.Task,
			})
			if leaf {
				candidate[index].Task = execution.SettledSweepMemberID(pkg, member, mode)
			}
		}
		digest, err := execution.DigestSweepTasks(planDigest, p.name, candidate)
		if err == nil && digest == signed {
			p.tasks = candidate
			return nil
		}
	}
	return checkPeerSweepGraph(derived, signed)
}

// checkPeerSweepGraph compares the graph a peer derived with the one the
// graph carrier signed.
func checkPeerSweepGraph(derived, signed string) error {
	if derived == signed {
		return nil
	}
	return execution.NewInterpretedMismatch(fmt.Errorf(pinnedPlanningPeerDigestMismatchErrorFormat,
		pinnedPlanningPeerSweepGraphMismatchErrorText, derived, signed))
}

// derivePeerSweep derives a sweep's plan and graph from the pinned envelope
// alone, and answers the graph's digest for the caller to compare with the
// signed carrier. Nothing it reads comes from the carrier or the ledger.
func derivePeerSweep(ctx context.Context, options peerReleasePlanningOptions) (_ *peerSweepPlan, _ string, err error) {
	inputs := options.Inputs
	if options.Binding.Run == pinnedPlanningAbsentText || options.Binding.Generation == pinnedPlanningAbsentText ||
		options.Binding.PlanDigest == pinnedPlanningAbsentText || options.Binding.GraphDigest == pinnedPlanningAbsentText {
		return nil, pinnedPlanningAbsentText, fmt.Errorf(pinnedPlanningPeerSweepIdentityIncompleteErrorText)
	}
	selection, err := decodePinnedSweepSelection(inputs)
	if err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	environment, err := openPeerPlanningEnvironment(ctx, options)
	if err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	materialized, private := environment.inputs, environment.app
	defer func() {
		if err != nil {
			err = errors.Join(err, materialized.close())
		}
	}()
	computed, err := private.computePlan(ctx)
	if err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	if computed.IsFatal() {
		return nil, pinnedPlanningAbsentText, fmt.Errorf(pinnedPlanningSweepPlanFatalErrorText)
	}
	digest, err := private.calculatePlanDigest(ctx, computed, ReleaseOptions{})
	if err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	if digest != options.Binding.PlanDigest {
		return nil, pinnedPlanningAbsentText, execution.NewInterpretedMismatch(fmt.Errorf(pinnedPlanningPeerDigestMismatchErrorFormat,
			pinnedPlanningPeerSweepPlanMismatchErrorText, digest, options.Binding.PlanDigest))
	}
	_, policy, err := private.marshalPinnedDocuments(selection)
	if err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	if !bytes.Equal(policy, inputs.Options) {
		return nil, pinnedPlanningAbsentText, execution.NewInterpretedMismatch(fmt.Errorf(pinnedPlanningPeerSweepPolicyMismatchErrorText))
	}
	if !private.scriptDefinedAnywhere(selection.Script) {
		return nil, pinnedPlanningAbsentText, fmt.Errorf(pinnedPlanningSweepScriptUndefinedErrorFormat, selection.Script)
	}
	window := WindowOptions{Since: selection.Since, Consumers: selection.Consumers,
		Filter: filter.Filter{Packages: selection.Packages, Spaces: selection.Spaces, Groups: selection.Groups}}
	if selection.Dir != pinnedPlanningAbsentText {
		window.Filter.Dir, err = rebasePlanningPath(
			filepath.Join(private.root, filepath.FromSlash(selection.Dir)), private.root, private.root)
		if err != nil {
			return nil, pinnedPlanningAbsentText, err
		}
	}
	_, covered, err := private.coveredSelection(ctx, computed, window)
	if err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	selected := slices.Clone(covered)
	slices.Sort(selected)
	if !slices.Equal(selected, selection.Covered) {
		return nil, pinnedPlanningAbsentText, execution.NewInterpretedMismatch(fmt.Errorf(pinnedPlanningPeerSweepCoverageMismatchErrorText))
	}
	work := &scriptWork{app: private, pl: computed, name: selection.Script, runtime: selection.Runtime,
		covered: coveredReleases(computed, covered)}
	if err := work.checkRunScriptGroups(covered); err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	pins := runtimePins{images: inputs.DockerImages}
	if err := pins.sweep(ctx, work, covered); err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	tasks := work.sweepReservations(covered)
	graphDigest, err := execution.DigestSweepTasks(digest, selection.Script, tasks)
	if err != nil {
		return nil, pinnedPlanningAbsentText, err
	}
	return &peerSweepPlan{app: private, inputs: materialized, plan: scriptSweepPlan(computed, selection.IgnoreOrder),
		covered: covered, tasks: tasks, name: selection.Script, onError: selection.OnError}, graphDigest, nil
}

func decodePinnedSweepSelection(inputs execution.PinnedRunInputs) (pinnedPlanningSelection, error) {
	selection, err := decodePinnedSelection(inputs.Selection)
	if err != nil ||
		selection.Command != pinnedPlanningRunCommandName || selection.Script == pinnedPlanningAbsentText || !IsValidOnError(selection.OnError) ||
		selection.Strict || selection.RequireRelease ||
		filepath.IsAbs(selection.Dir) || selection.Dir == pinnedPlanningParentPath ||
		strings.HasPrefix(filepath.Clean(selection.Dir), pinnedPlanningParentPath+string(filepath.Separator)) {
		return pinnedPlanningSelection{}, fmt.Errorf(pinnedPlanningSweepSelectionInvalidErrorText)
	}
	encodedHash, err := hex.DecodeString(selection.ArgsSHA256)
	if err != nil || len(encodedHash) != pinnedPlanningArgumentDigestBytes || selection.ArgsSHA256 != hex.EncodeToString(encodedHash) {
		return pinnedPlanningSelection{}, fmt.Errorf(pinnedPlanningSweepArgumentsDigestAbsentErrorText)
	}
	anchor := inputs.SinceAnchor
	if anchor == nil {
		if selection.Since != pinnedPlanningAbsentText && selection.Since != SinceAll {
			return pinnedPlanningSelection{}, fmt.Errorf(pinnedPlanningSweepRevisionCarrierAbsentErrorText)
		}
	} else if anchor.Repository != inputs.RootRepository || anchor.OID == pinnedPlanningAbsentText || selection.Since != anchor.OID {
		return pinnedPlanningSelection{}, fmt.Errorf(pinnedPlanningSweepRevisionMismatchErrorText)
	}
	if !slices.IsSorted(selection.Covered) {
		return pinnedPlanningSelection{}, fmt.Errorf(pinnedPlanningSweepCoverageNoncanonicalErrorText)
	}
	return selection, nil
}
