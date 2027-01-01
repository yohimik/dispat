// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package models

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

const FlowStageLogin = "login"

func acceptsInlineFlowGroup(key string) bool {
	switch key {
	case FlowStageSign, FlowStageVersion, FlowStagePropagate, FlowStageBuild,
		FlowStageTest, FlowStageLogin, FlowStagePublish, FlowStageAnnounce:
		return true
	default:
		return false
	}
}

func readInlineFlowGroup(key string, fields map[string]any, at string, readList FlowListReader) (StageConfig, error) {
	for field, value := range fields {
		if strings.EqualFold(field, "script") && value != nil {
			return StageConfig{}, fmt.Errorf("%s: a stage command uses script or group", at)
		}
	}
	groupFields := make(map[string]any)
	stageFields := make(map[string]any)
	seen := make(map[string]string)
	for _, field := range sortedMapKeys(fields) {
		value := fields[field]
		if value == nil {
			continue
		}
		fold := strings.ToLower(field)
		if prior, duplicate := seen[fold]; duplicate {
			return StageConfig{}, fmt.Errorf("%s: keys %q and %q are one name written twice", at, prior, field)
		}
		seen[fold] = field
		switch fold {
		case "group", SettleKey:
			groupFields[field] = value
		default:
			if key == FlowStageLogin {
				return StageConfig{}, fmt.Errorf("%s: login group accepts only group and settle, found %q", at, field)
			}
			stageFields[field] = value
		}
	}
	group, err := NormalizeScriptEntry(groupFields, at, readList)
	if err != nil {
		return StageConfig{}, err
	}
	stage, err := readStageObject(stageFields, at, readList)
	if err != nil {
		return StageConfig{}, err
	}
	stage.Group, stage.Settle = group.Group.Members, group.Group.Settle
	return stage, nil
}

func canonicalInlineFlowGroup(stage StageConfig) map[string]any {
	entry := map[string]any{"group": stage.Group}
	if stage.Settle != "" {
		entry[SettleKey] = stage.Settle
	}
	if stage.Label != "" {
		entry["label"] = stage.Label
	}
	for key, targets := range map[string][]string{
		"before": stage.Before, "after": stage.After, "parallel": stage.Parallel,
	} {
		if targets != nil {
			entry[key] = targets
		}
	}
	return entry
}

// validateInlineFlowGroups keeps Go-constructed inline entries subject to
// the same command choices and group shape as decoded entries.
func (f SpaceFlowConfig) validateInlineFlowGroups() error {
	commands := f.entryFields()
	names := slices.Sorted(maps.Keys(f.Stages))
	foldedCounts := make(map[string]int, len(names))
	for _, name := range names {
		foldedCounts[strings.ToLower(name)]++
	}
	for _, name := range names {
		stage := f.Stages[name]
		if stage.Group == nil && stage.Settle == "" {
			continue
		}
		key := strings.ToLower(name)
		at := "flow." + name
		if stage.Group == nil {
			return fmt.Errorf("%s: unknown key %q without group", at, SettleKey)
		}
		if !acceptsInlineFlowGroup(key) {
			return fmt.Errorf("%s: inline groups require a built-in script slot", at)
		}
		if foldedCounts[key] > 1 {
			return fmt.Errorf("%s: stage name is written twice", at)
		}
		if stage.Script != nil || *commands[key] != nil {
			return fmt.Errorf("%s: a stage command uses script or group", at)
		}
		if key == FlowStageLogin &&
			(stage.Label != "" || stage.Before != nil || stage.After != nil || stage.Parallel != nil) {
			return fmt.Errorf("%s: login group accepts only group and settle", at)
		}
		group := ScriptGroupConfig{Members: stage.Group, Settle: stage.Settle}
		if err := group.validate(at); err != nil {
			return err
		}
	}
	return nil
}
