// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package models

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Settlement names are shared by script declarations and command-line overrides.
const (
	SettleKey  = "settle"
	SettleAll  = "all"
	SettleAny  = "any"
	SettleRace = "race"
)

// IsValidSettle checks an explicit value. Only omission supplies the default.
func IsValidSettle(value string) bool {
	return value == SettleAll || value == SettleAny || value == SettleRace
}

const (
	scriptGroupUnknownFormat     = "%s: unknown key %q; a script group names group and " + SettleKey
	scriptGroupSettleFormat      = "%s: wants all, any or race"
	scriptGroupPathSeparator     = "."
	scriptGroupSettleSuffix      = scriptGroupPathSeparator + SettleKey
	scriptGroupBeforeKey         = "before"
	scriptGroupAfterKey          = "after"
	scriptGroupKind              = "script"
	scriptGroupMemberCount       = 2
	scriptGroupPathPrefix        = "scripts."
	scriptGroupCollisionFormat   = "scripts: keys %q and %q are one name written twice"
	scriptGroupCardinalityFormat = "%s.group: wants at least two distinct script names"
	scriptGroupDuplicateFormat   = "%s.group: repeated member %q"
	scriptGroupEmptyFormat       = "%s.group contains an empty script reference"
	scriptGroupNameError         = "scripts contains an empty script name"
)

// ScriptGroupConfig contains references, never the expanded commands. A
// package may override a referenced script without redeclaring the group.
type ScriptGroupConfig struct {
	Members []string
	Origin  string
	Settle  string `json:",omitempty"`
}

// ScriptBindings keeps both forms of the same namespace together for lookup.
type ScriptBindings struct {
	Scripts map[string]Script
	Groups  map[string]ScriptGroupConfig
}

// Script returns an ordered view for callers which run scripts sequentially.
// A group remains a binding in provisional scopes missing some of its leaves.
func (bindings ScriptBindings) Script(ref string) (Script, bool) {
	_, group, grouped := FoldLookup(bindings.Groups, ref)
	if !grouped {
		_, commands, found := FoldLookup(bindings.Scripts, ref)
		return commands, found
	}
	var commands Script
	for _, member := range group.Members {
		_, leaf, found := FoldLookup(bindings.Scripts, member)
		if !found {
			return nil, true
		}
		commands = append(commands, leaf...)
	}
	return commands, true
}

// ScriptEntry is one declaration. A non-nil Group replaces the command form.
type ScriptEntry struct {
	Commands Script
	Group    *ScriptGroupConfig
}

// NormalizeScriptEntry accepts script references such as test:unit. Only
// flow entries have placement keys, including stages with inline groups.
func NormalizeScriptEntry(value any, at string, placement FlowListReader) (ScriptEntry, error) {
	object, ok := value.(map[string]any)
	if !ok || !declaresStageGroup(object) {
		commands, err := NormalizeScript(value, at)
		return ScriptEntry{Commands: commands}, err
	}
	for _, key := range sortedMapKeys(object) {
		if object[key] != nil && (strings.EqualFold(key, scriptGroupBeforeKey) || strings.EqualFold(key, scriptGroupAfterKey)) {
			return ScriptEntry{}, fmt.Errorf(scriptGroupUnknownFormat, at+scriptGroupPathSeparator+key, key)
		}
	}
	var fields StageGroupConfig
	var group ScriptGroupConfig
	if err := fields.readFields(object, at, groupReader{
		kind: scriptGroupKind, placement: placement, settle: &group.Settle,
	}); err != nil {
		return ScriptEntry{}, err
	}
	group.Members = fields.Members
	group.Origin = fields.Origin
	return ScriptEntry{Group: &group}, group.validate(at)
}

// Bind replaces the whole declaration at its written key.
func (bindings *ScriptBindings) Bind(name string, entry ScriptEntry) {
	if entry.Group != nil {
		if bindings.Groups == nil {
			bindings.Groups = make(map[string]ScriptGroupConfig)
		}
		delete(bindings.Scripts, name)
		bindings.Groups[name] = *entry.Group
		return
	}
	if bindings.Scripts == nil {
		bindings.Scripts = make(map[string]Script)
	}
	delete(bindings.Groups, name)
	bindings.Scripts[name] = entry.Commands
}

func (group ScriptGroupConfig) validate(at string) error {
	if group.Settle != "" && !IsValidSettle(group.Settle) {
		return fmt.Errorf(scriptGroupSettleFormat, at+scriptGroupSettleSuffix)
	}
	if len(group.Members) < scriptGroupMemberCount {
		return fmt.Errorf(scriptGroupCardinalityFormat, at)
	}
	for i, member := range group.Members {
		if member == "" {
			return fmt.Errorf(scriptGroupEmptyFormat, at)
		}
		for _, prior := range group.Members[:i] {
			if strings.EqualFold(prior, member) {
				return fmt.Errorf(scriptGroupDuplicateFormat, at, member)
			}
		}
	}
	return nil
}

// ValidateGroups checks declarations only. Member lookup belongs to the
// consumer's effective scope, which can include package-folder files.
func (bindings ScriptBindings) ValidateGroups() error {
	if len(bindings.Groups) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(bindings.Groups))
	for i, name := range names {
		if name == "" {
			return fmt.Errorf(scriptGroupNameError)
		}
		if command, _, found := FoldLookup(bindings.Scripts, name); found {
			return fmt.Errorf(scriptGroupCollisionFormat, command, name)
		}
		for _, prior := range names[:i] {
			if strings.EqualFold(prior, name) {
				return fmt.Errorf(scriptGroupCollisionFormat, prior, name)
			}
		}
		if err := bindings.Groups[name].validate(scriptGroupPathPrefix + name); err != nil {
			return err
		}
	}
	return nil
}

func (bindings ScriptBindings) declarations() (map[string]any, error) {
	if err := bindings.ValidateGroups(); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(bindings.Scripts)+len(bindings.Groups))
	for name, script := range bindings.Scripts {
		out[name] = script
	}
	for name, group := range bindings.Groups {
		entry := map[string]any{"group": group.Members}
		if group.Settle != "" {
			entry[SettleKey] = group.Settle
		}
		out[name] = entry
	}
	return out, nil
}

// scriptEntries is the scripts key of the JSON document. The legacy Script
// type stays a command list, so an object can never become shell text.
type scriptEntries ScriptBindings

func (entries *scriptEntries) UnmarshalJSON(source []byte) error {
	// Keep the released map decoder for ordinary scripts, including duplicate
	// keys, explicit empty maps and the Script decoder's own diagnostics.
	var plain map[string]Script
	ordinaryErr := json.Unmarshal(source, &plain)
	if ordinaryErr == nil {
		if plain == nil {
			*entries = scriptEntries{}
			return nil
		}
		if entries.Scripts == nil {
			entries.Scripts = plain
		} else {
			maps.Copy(entries.Scripts, plain)
		}
		for name := range plain {
			delete(entries.Groups, name)
		}
		return ScriptBindings(*entries).ValidateGroups()
	}
	var object map[string]any
	if err := json.Unmarshal(source, &object); err != nil || !isGroupedDeclaration(object) {
		return ordinaryErr
	}
	for _, name := range sortedMapKeys(object) {
		entry, err := NormalizeScriptEntry(object[name], scriptGroupPathPrefix+name, readFlowList)
		if err != nil {
			return err
		}
		(*ScriptBindings)(entries).Bind(name, entry)
	}
	return ScriptBindings(*entries).ValidateGroups()
}

func isGroupedDeclaration(entries map[string]any) bool {
	for _, value := range entries {
		if object, ok := value.(map[string]any); ok && declaresStageGroup(object) {
			return true
		}
	}
	return false
}
