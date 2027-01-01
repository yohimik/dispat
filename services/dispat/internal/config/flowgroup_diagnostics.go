// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"fmt"
	"maps"
	"slices"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	groupBeforeKey       = "before"
	groupAfterKey        = "after"
	stageParallelKey     = "parallel"
	groupSelfOrderFormat = "flow.%s.%s names %q, which orders a member against itself (stage order condition 1)"
)

// Keep the graph's ordered (stage, name) pairs. Only on a name refusal
// trace them back to the declarations that produced them.
func attributeGroupPlacements(flow *SpaceFlowConfig, diagnostics []model.StageDiagnostic) {
	if len(flow.Groups) == 0 || len(diagnostics) == 0 || diagnostics[0].Code != model.CodeStageUnknown {
		return
	}
	groups := make(map[string][]string)
	for _, name := range slices.Sorted(maps.Keys(flow.Groups)) {
		for _, member := range flow.Groups[name].Members {
			stage := placementStage(member)
			groups[stage] = append(groups[stage], name)
		}
	}
	for i := range diagnostics {
		d := &diagnostics[i]
		var messages []string
		for _, name := range groups[d.Stage] {
			group := flow.Groups[name]
			for _, placement := range []struct {
				key     string
				targets []string
			}{{groupBeforeKey, group.Before}, {groupAfterKey, group.After}} {
				for _, target := range placement.targets {
					if !matchesPlacement(d, target, flow.Groups) {
						continue
					}
					message := model.UnknownStageMessage(name, placement.key, target)
					if d.Stage == d.Names[0] {
						message = fmt.Sprintf(groupSelfOrderFormat, name, placement.key, target)
					}
					messages = append(messages, message)
				}
			}
		}
		if len(messages) == 0 {
			continue
		}
		if key := memberConstraintKey(flow, d); key != "" {
			d.Message = model.UnknownStageMessage(d.Stage, key, d.Names[0])
			d.OtherPlacements = messages
			continue
		}
		d.Message, d.OtherPlacements = messages[0], messages[1:]
	}
}

func memberConstraintKey(flow *SpaceFlowConfig, d *model.StageDiagnostic) string {
	entry := stageObjectValue(flow, d.Stage)
	if d.Stage == public.FlowStageVersion {
		entry = versionStageEntry(flow)
	}
	for _, target := range entry.Before {
		if matchesPlacement(d, target, flow.Groups) {
			return groupBeforeKey
		}
	}
	for _, target := range entry.After {
		if matchesPlacement(d, target, flow.Groups) {
			return groupAfterKey
		}
	}
	for _, target := range entry.Parallel {
		if placementStage(target) == d.Names[0] {
			return stageParallelKey
		}
	}
	return ""
}

func matchesPlacement(d *model.StageDiagnostic, target string, groups map[string]public.StageGroupConfig) bool {
	group, ok := groups[target]
	if !ok {
		return placementStage(target) == d.Names[0]
	}
	// Every surviving target member exists, so only a self-edge can fail.
	return d.Stage == d.Names[0] && slices.ContainsFunc(group.Members, func(member string) bool {
		return placementStage(member) == d.Stage
	})
}

func placementStage(name string) string {
	if name == public.FlowStagePropagate {
		return public.FlowStageVersion
	}
	return name
}
