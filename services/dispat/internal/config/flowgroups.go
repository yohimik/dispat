// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const missingGroupMemberErrorFormat = "%s.group: %q is not an ordinary stage of this package"

type missingGroupMemberError struct {
	location string
	member   string
}

func (e *missingGroupMemberError) Error() string {
	return fmt.Sprintf(missingGroupMemberErrorFormat, e.location, e.member)
}

// expandStageGroups only changes the package's fresh specifications, leaving
// the underlying flow entries intact for its siblings and for config writes.
func expandStageGroups(flow *SpaceFlowConfig, specs []model.StageSpec) error {
	if len(flow.Groups) == 0 {
		return nil
	}
	if err := flow.ValidateStageGroups(); err != nil {
		return err
	}
	index := make(map[string]int, len(specs))
	for i := range specs {
		index[specs[i].Name] = i
	}
	// A group may target one declared later. Even an empty group must
	// stay in the index so its name drops instead of reaching E230.
	names := slices.Sorted(maps.Keys(flow.Groups))
	membersByGroup := make(map[string][]string, len(names))
	for _, name := range names {
		group := flow.Groups[name]
		members := make([]string, 0, len(group.Members))
		for _, member := range group.Members {
			if member == public.FlowStagePropagate {
				member = public.FlowStageVersion
			}
			if _, present := index[member]; present {
				members = append(members, member)
				continue
			}
			switch member {
			case public.FlowStageSign, public.FlowStageSyncLock, public.FlowStageTest,
				public.FlowStagePublish, public.FlowStageAnnounce:
				continue
			}
			return &missingGroupMemberError{location: group.GroupLocation(name), member: member}
		}
		slices.SortFunc(members, func(a, b string) int {
			if order := cmp.Compare(model.StageRank(a), model.StageRank(b)); order != 0 {
				return order
			}
			return cmp.Compare(a, b)
		})
		membersByGroup[name] = members
	}
	for i := range specs {
		spec := &specs[i]
		spec.Before = expandPlacementTargets(spec.Before, membersByGroup)
		spec.After = expandPlacementTargets(spec.After, membersByGroup)
		// Parallel still borrows its backing array from the shared flow.
		spec.Parallel = slices.Clip(spec.Parallel)
	}
	for _, name := range names {
		members := membersByGroup[name]
		if len(members) == 0 {
			continue
		}
		group := flow.Groups[name]
		before := expandPlacementTargets(group.Before, membersByGroup)
		after := expandPlacementTargets(group.After, membersByGroup)
		for i, member := range members {
			spec := &specs[index[member]]
			spec.Before = append(spec.Before, before...)
			spec.After = append(spec.After, after...)
			if i+1 < len(members) {
				spec.Parallel = append(spec.Parallel, members[i+1:]...)
			}
		}
	}
	return nil
}

func expandPlacementTargets(targets []string, membersByGroup map[string][]string) []string {
	var expanded []string
	for _, target := range targets {
		if members, isGroup := membersByGroup[target]; isGroup {
			expanded = append(expanded, members...)
			continue
		}
		expanded = append(expanded, target)
	}
	return expanded
}
