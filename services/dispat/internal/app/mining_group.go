// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/groupwork"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	minedGroupSourceError = "mined script group %q has no source release for package %q"
	minedGroupRootError   = "mined script group %q has no private artifact destination for package %q"
)

// minedOutputs reserves destinations only for a group selected for mining.
// The union bounds the files the group can install. Mining checks each
// assignment separately against that member's own declared roots.
func (w *scriptWork) minedOutputs(ctx context.Context, rel *plan.Release, members []model.ScriptMember) (*groupwork.MinedOutputs, error) {
	space := rel.Pkg.Space
	if w.session == nil || space.RunOnly.ResolveBuild() == public.RunOnlyOrchestrator ||
		!w.session.IsRequired(config.ResolveMining(space.Mining, w.name, false)) {
		return nil, nil
	}
	source := w.miningPlan.Releases[rel.Pkg.Name]
	if source == nil || source.Pkg == nil {
		return nil, fmt.Errorf(minedGroupSourceError, w.name, rel.Pkg.Name)
	}
	root := w.app.root
	if w.app.workspace != nil {
		root = source.Pkg.RepoRoot
	}
	groupRoots, shared := w.app.cfg.FindRunOutputs(w.name)
	declared := slices.Clone(groupRoots)
	for _, member := range members {
		if !shared {
			roots, _ := w.app.cfg.FindRunOutputs(member.Name)
			declared = append(declared, roots...)
		}
		if member.Name == "build" && len(space.BuildOutputs) > 0 {
			dir, err := filepath.Rel(root, source.Pkg.Dir)
			if err != nil {
				return nil, err
			}
			for _, output := range space.BuildOutputs {
				declared = append(declared, filepath.Join(dir, output))
			}
		}
	}
	slices.Sort(declared)
	return groupwork.NewMinedOutputs(ctx, root, slices.Compact(declared))
}

func (w *scriptWork) mineGroupMember(ctx context.Context, rel *plan.Release, member model.ScriptMember, root string) (bool, []string, error) {
	space := rel.Pkg.Space
	selection := runtimeSelection{runtime: space.Runtime, overrides: space.Runtimes, script: member.Name, override: w.runtime}
	return w.app.mineInvocation(ctx, miningInvocation{session: w.session, plan: w.miningPlan, release: rel,
		selection: selection, commands: member.Commands, workspace: w.wsVars, args: w.args,
		groupName: w.name, memberRoot: root})
}

// Keep Git input checks on the owning checkout even when the member's
// paid artifacts will be installed in its private staging directory.
func (a *App) minedGroupSource(invocation miningInvocation) (*plan.Release, error) {
	pkg := invocation.release.Pkg.Name
	source := invocation.plan.Releases[pkg]
	if source == nil || source.Pkg == nil {
		return nil, fmt.Errorf(minedGroupSourceError, invocation.groupName, pkg)
	}
	sourceRoot := a.root
	if a.workspace != nil {
		sourceRoot = source.Pkg.RepoRoot
	}
	if !filepath.IsAbs(invocation.memberRoot) || filepath.Clean(invocation.memberRoot) == filepath.Clean(sourceRoot) {
		return nil, fmt.Errorf(minedGroupRootError, invocation.groupName, pkg)
	}
	return source, nil
}
