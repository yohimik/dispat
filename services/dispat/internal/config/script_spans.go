// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"strings"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const scriptFlowPrefix = "flow."

// ScriptSpans returns the ordered root hook references only when flattening
// their commands would discard a group boundary.
func ScriptSpans(c *File, refs []string) []model.ScriptSpan {
	return rootScope(c).spans(refs)
}

func (s scriptScope) spans(refs []string) []model.ScriptSpan {
	if len(s.Groups) == 0 {
		return nil
	}
	var spans []model.ScriptSpan
	start := 0
	for i, ref := range refs {
		_, group, found := public.FoldLookup(s.Groups, ref)
		if !found {
			continue
		}
		if start < i {
			spans = append(spans, model.ScriptSpan{Commands: s.commands(refs[start:i])})
		}
		members := model.ResolveScriptMembers(s.Scripts, group)
		if members == nil {
			return nil
		}
		spans = append(spans, model.ScriptSpan{Members: members, Settle: group.Settle})
		start = i + 1
	}
	if len(spans) > 0 && start < len(refs) {
		spans = append(spans, model.ScriptSpan{Commands: s.commands(refs[start:])})
	}
	return spans
}

func (s scriptScope) stageScriptGroups(sc SpaceConfig) map[string][]model.ScriptSpan {
	refs := scriptRefs(&sc)
	if av, _ := resolveAutoVersionSetting(sc); av.IsEnabled() {
		refs[public.FlowStageSyncLock] = av.SyncLock
	}
	var result map[string][]model.ScriptSpan
	for key, names := range refs {
		spans := s.spans(names)
		if spans == nil {
			continue
		}
		if result == nil {
			result = make(map[string][]model.ScriptSpan)
		}
		name := strings.TrimPrefix(key, scriptFlowPrefix)
		switch name {
		case public.FlowStageVersion, public.FlowStagePropagate:
			name = resolveVersionStage(sc).String()
		case "beforeVersion", "beforePropagate":
			name = "before" + resolveVersionStage(sc).Title()
		case "postVersion", "postPropagate":
			name = "post" + resolveVersionStage(sc).Title()
		}
		result[name] = spans
	}
	for name, entry := range sc.Flow.Stages {
		if entry.Group == nil {
			continue
		}
		members := model.ResolveScriptMembers(s.Scripts, inlineFlowScriptGroup(entry))
		if members == nil {
			continue
		}
		if result == nil {
			result = make(map[string][]model.ScriptSpan)
		}
		result[flowStageRuntimeName(sc, name)] = []model.ScriptSpan{{Members: members, Settle: entry.Settle}}
	}
	return result
}

func inlineFlowScriptGroup(entry public.StageConfig) public.ScriptGroupConfig {
	return public.ScriptGroupConfig{Members: entry.Group, Settle: entry.Settle}
}

func (s scriptScope) flowCommands(flow *SpaceFlowConfig, name string, refs []string) []string {
	if entry := stageObjectValue(flow, name); entry.Group != nil {
		refs = entry.Group
	}
	return s.commands(refs)
}
