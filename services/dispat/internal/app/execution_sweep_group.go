// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"fmt"
	"path/filepath"
	"slices"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func sweepTaskID(pkg string) string {
	return pkg + choreographyTaskPartSeparatorText + execution.KindRun
}

func (w *scriptWork) sweepReservations(covered []string) []execution.ReservationTask {
	var tasks []execution.ReservationTask
	for _, rel := range w.resolveReachedReleases(covered) {
		space := rel.Pkg.Space
		command := execution.ReservationTask{
			Task: sweepTaskID(rel.Pkg.Name), Kind: execution.KindRun,
			Platforms: space.BuildPlatforms,
			Placement: execution.ResolveStagePlacement(execution.StageBuild,
				space.RunOnly.ResolveBuild(), len(space.LoginScript) > 0),
		}
		members, _ := space.RunScriptGroup(w.name)
		if len(members) == 0 {
			tasks = append(tasks, command)
			continue
		}
		for index := range members {
			command.Task = execution.SettledSweepMemberID(rel.Pkg.Name, index, w.scriptGroupSettle(rel))
			tasks = append(tasks, command)
		}
		tasks = append(tasks, execution.ReservationTask{Task: sweepTaskID(rel.Pkg.Name),
			Kind: execution.KindRun, Placement: execution.PlacementOrchestrator})
	}
	return tasks
}

// The signed graph gives every member independent failure state. The frame
// still names the actual source package, stage and declared script.
func resolveSweepMember(pl *plan.Plan, selected string, spec execution.ChoreographyTaskSpec) (*plan.Release, model.ScriptMember) {
	pkg, index, leaf := execution.SweepMember(spec)
	rel := pl.Releases[pkg]
	if rel == nil || rel.Pkg == nil || rel.Pkg.Space == nil {
		return nil, model.ScriptMember{}
	}
	if !leaf {
		_, cmds, ok := public.FoldLookup(rel.Pkg.Space.Scripts, selected)
		if ok {
			return rel, model.ScriptMember{Name: selected, Commands: cmds}
		}
		return rel, model.ScriptMember{}
	}
	members, err := rel.Pkg.Space.RunScriptGroup(selected)
	if err != nil || index >= len(members) {
		return nil, model.ScriptMember{}
	}
	return rel, members[index]
}

// Only explicit group roots grant the same authority to all members. Without
// an override the union arises at merge, never by widening a member's grant.
func (w *scriptWork) sweepRoots(member string) []string {
	if member == w.name || w.app == nil || w.app.cfg == nil {
		return w.roots
	}
	if roots, found := w.app.cfg.FindRunOutputs(w.name); found {
		return roots
	}
	roots, _ := w.app.cfg.FindRunOutputs(member)
	return roots
}

// Member artifacts are relative to the owning repository, even when the
// operator invoked run from ".". The peer uses its own pinned checkout.
func (w *scriptWork) sweepBindingContext(pl *plan.Plan, spec execution.ChoreographyTaskSpec) (execution.ChoreographyBindingOutputContext, error) {
	rel, member := resolveSweepMember(pl, w.name, spec)
	if rel == nil || rel.Pkg == nil {
		return execution.ChoreographyBindingOutputContext{}, fmt.Errorf(missingSweepPinnedPackageErrorFormat, spec.Task)
	}
	output := execution.ChoreographyBindingOutputContext{
		Repository: rel.Pkg.Repository, Package: rel.Pkg.Name,
		SourceRoot: rel.Pkg.Dir, Roots: slices.Clone(w.sweepRoots(member.Name))}
	if _, _, leaf := execution.SweepMember(spec); !leaf || len(output.Roots) == 0 {
		return output, nil
	}
	for _, source := range w.app.resolveInputSources(pl)(rel.Pkg.Name) {
		if source.Name == output.Repository && source.Dir != "" {
			root, err := filepath.Abs(source.Dir)
			output.SourceRoot = root
			return output, err
		}
	}
	return execution.ChoreographyBindingOutputContext{}, fmt.Errorf(missingSweepPinnedPackageErrorFormat, spec.Task)
}

// A signed member path travels in the authenticated export and its input
// manifest. Its duplicate environment entry must not bind the first node's
// private absolute spelling. Each worker appends the rehomed output variables
// after installing and checking those exact inputs.
func sweepFrameEnv(opts release.ComputedSweepFrameEnvOptions, state execution.ChoreographyVerifiedBindingState) []string {
	var shadow *plan.Release
	for index, output := range opts.Visible.Outputs {
		carried := state.VerifiedCarriedExports[output]
		if !carried.IsSweepMember || carried.Signed.DeclaredPath == nil {
			continue
		}
		if shadow == nil {
			visible := *opts.Visible
			visible.Outputs = slices.Clone(visible.Outputs)
			shadow = &visible
			opts.Visible = shadow
		}
		shadow.Outputs[index].Value = ""
	}
	return release.ComputedSweepFrameEnv(opts)
}
