// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"reflect"
	"strings"
	"testing"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

func TestNamedStageGroupUnionAndIsolation(t *testing.T) {
	before := make([]string, 1, 4)
	before[0] = "publish"
	flow := &SpaceFlowConfig{Groups: map[string]public.StageGroupConfig{
		"first":  {Members: []string{"unit", "integration", "analysis"}, Before: []string{"build"}},
		"second": {Members: []string{"test", "integration"}, After: []string{"version"}},
	}}
	ordinary := []model.StageSpec{{Name: "unit"}, {Name: "analysis"},
		{Name: "integration", Before: before, Parallel: []string{"independent"}}}
	specs := append([]model.StageSpec(nil), ordinary...)
	if err := expandStageGroups(flow, specs); err != nil {
		t.Fatal(err)
	}
	if want := (model.StageSpec{Name: "integration", Before: []string{"publish", "build"},
		After: []string{"version"}, Parallel: []string{"independent", "unit"}}); !reflect.DeepEqual(specs[2], want) {
		t.Fatalf("integration = %#v, want %#v", specs[2], want)
	}
	if want := []string{"integration", "unit"}; !reflect.DeepEqual(specs[1].Parallel, want) {
		t.Fatalf("analysis pair assertions = %#v, want %v", specs[1].Parallel, want)
	}
	if before[:cap(before)][1] != "" || len(ordinary[2].Parallel) != 1 {
		t.Fatalf("expanded a shared stage: %#v", ordinary)
	}
}

func TestNamedStageGroupMergedKindCollisionAndReplacement(t *testing.T) {
	group := &SpaceFlowConfig{Groups: map[string]public.StageGroupConfig{
		"checks": {Members: []string{"unit", "integration"}, Before: []string{"build"}},
	}}
	stage := &SpaceFlowConfig{Stages: map[string]public.StageConfig{"checks": {}}}
	for _, flow := range []*SpaceFlowConfig{mergeFlow(group, stage), mergeFlow(stage, group)} {
		if err := flow.ValidateStageGroups(); err == nil || !strings.Contains(err.Error(), "clashes") {
			t.Fatalf("unexpected merged validation result: %v", err)
		}
	}
	replaced := mergeFlow(group, &SpaceFlowConfig{Groups: map[string]public.StageGroupConfig{
		"checks": {Members: []string{"unit", "test"}, After: []string{"build"}},
	}})
	if len(replaced.Groups["checks"].Before) != 0 || len(group.Groups["checks"].Before) != 1 {
		t.Fatal("replacement kept old placement or changed a sibling")
	}
}

func TestNamedStageGroupUsesPresentSyncLock(t *testing.T) {
	flow := &SpaceFlowConfig{Groups: map[string]public.StageGroupConfig{
		"checks": {Members: []string{"syncLock", "unit"}, After: []string{"build"}},
	}}
	absent := []model.StageSpec{{Name: "unit"}}
	present := []model.StageSpec{{Name: "unit"}, {Name: "syncLock"}}
	for _, specs := range [][]model.StageSpec{absent, present} {
		if err := expandStageGroups(flow, specs); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(specs[0].After, []string{"build"}) || len(specs[0].Parallel) != 0 {
			t.Fatalf("unit = %#v", specs[0])
		}
	}
	if !reflect.DeepEqual(present[1].After, []string{"build"}) ||
		!reflect.DeepEqual(present[1].Parallel, []string{"unit"}) {
		t.Fatalf("syncLock = %#v", present[1])
	}
}
