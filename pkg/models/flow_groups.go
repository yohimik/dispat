package models

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// StageGroupConfig places existing stages together and asserts that none
// orders another. Origin identifies the declaration in configuration errors.
type StageGroupConfig struct {
	Members []string
	Before  []string
	After   []string
	Origin  string
}

func declaresStageGroup(object map[string]any) bool {
	for key, value := range object {
		if strings.EqualFold(key, "group") && value != nil {
			return true
		}
	}
	return false
}

func (f *SpaceFlowConfig) readStageGroup(name string, object map[string]any, at string, readList FlowListReader) error {
	var group StageGroupConfig
	if err := group.readFields(object, at, groupReader{kind: "stage", placement: readList}); err != nil {
		return err
	}
	if err := validateStageGroup(name, group); err != nil {
		return err
	}
	if f.Groups == nil {
		f.Groups = make(map[string]StageGroupConfig)
	}
	f.Groups[name] = group
	return nil
}

// The declaration shape is shared, but scripts and stages have different
// name spaces and resolve their members at different times.
type groupReader struct {
	kind      string
	placement FlowListReader
	settle    *string // Only script groups accept a settlement rule.
}

func (group *StageGroupConfig) readFields(object map[string]any, at string, reader groupReader) error {
	group.Origin = at
	seen := make(map[string]string)
	for _, key := range sortedMapKeys(object) {
		fold := strings.ToLower(key)
		value := object[key]
		if fold == SettleKey && reader.settle != nil && value == nil {
			continue
		}
		where := at + "." + key
		if first, duplicate := seen[fold]; duplicate {
			return fmt.Errorf("%s: keys %q and %q are one name written twice", at, first, key)
		}
		seen[fold] = key
		if fold == SettleKey && reader.settle != nil {
			mode, ok := value.(string)
			if !ok || !IsValidSettle(mode) {
				return fmt.Errorf(scriptGroupSettleFormat, where)
			}
			*reader.settle = mode
			continue
		}
		var err error
		switch fold {
		case "group":
			switch value.(type) {
			case []any, []string:
				group.Members, err = readFlowList(value, where)
			default:
				return fmt.Errorf("%s: wants an array of %s names", where, reader.kind)
			}
		case "before":
			if value != nil {
				group.Before, err = reader.placement(value, where)
			}
		case "after":
			if value != nil {
				group.After, err = reader.placement(value, where)
			}
		default:
			if reader.settle != nil {
				return fmt.Errorf(scriptGroupUnknownFormat, where, key)
			}
			return fmt.Errorf("%s: unknown key %q; a group names group, before and after", where, key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// GroupLocation reports the declared key path, including for typed callers.
func (g StageGroupConfig) GroupLocation(name string) string {
	if g.Origin != "" {
		return g.Origin
	}
	return "flow." + name
}

func validateStageGroup(name string, group StageGroupConfig) error {
	at := group.GroupLocation(name)
	_, _, hook := FlowHookStage(name)
	fold := strings.ToLower(name)
	for _, reserved := range flowEntryOrder {
		if strings.EqualFold(name, reserved) {
			return fmt.Errorf("%s: %q is reserved for an ordinary stage or hook", at, name)
		}
	}
	if !IsFlowStageName(name) || hook || IsFixedFlowStage(name) ||
		fold == FlowStageRecord || fold == "tests" || fold == "beforetests" || fold == "posttests" {
		return fmt.Errorf("%s: %q cannot name a stage group", at, name)
	}
	if len(group.Members) < 2 {
		return fmt.Errorf("%s.group: wants at least two distinct stage names", at)
	}
	seen := make(map[string]bool, len(group.Members))
	for _, member := range group.Members {
		if strings.EqualFold(member, "tests") {
			return fmt.Errorf("%s.group: stage %q was renamed to test", at, member)
		}
		_, _, hook := FlowHookStage(member)
		if !IsFlowStageName(member) || hook || strings.EqualFold(member, FlowStageRecord) {
			return fmt.Errorf("%s.group: %q cannot be a group member", at, member)
		}
		canonical := member
		if member == FlowStagePropagate {
			canonical = FlowStageVersion
		}
		if seen[canonical] {
			return fmt.Errorf("%s.group: repeated member %q", at, member)
		}
		seen[canonical] = true
	}
	for _, placement := range []struct {
		key     string
		targets []string
	}{{"before", group.Before}, {"after", group.After}} {
		for _, target := range placement.targets {
			if strings.EqualFold(target, "tests") {
				return fmt.Errorf("%s.%s: stage constraint %q was renamed to test", at, placement.key, target)
			}
		}
	}
	return nil
}

// ValidateStageGroups checks typed declarations and clashes with effective
// stage keys without resolving package-dependent member presence.
func (f SpaceFlowConfig) ValidateStageGroups() error {
	if err := f.validateInlineFlowGroups(); err != nil {
		return err
	}
	if len(f.Groups) == 0 {
		return nil
	}
	stages := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(f.Stages)) {
		stages[strings.ToLower(name)] = name
	}
	for _, hook := range slices.Sorted(maps.Keys(f.StageHooks)) {
		stages[strings.ToLower(hook)] = hook
		if name, _, ok := FlowHookStage(hook); ok {
			if _, exists := stages[strings.ToLower(name)]; !exists {
				stages[strings.ToLower(name)] = hook
			}
		}
	}
	groups := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(f.Groups)) {
		group := f.Groups[name]
		if err := validateStageGroup(name, group); err != nil {
			return err
		}
		key := strings.ToLower(name)
		at := group.GroupLocation(name)
		if stage, exists := stages[key]; exists {
			return fmt.Errorf("%s: group %q clashes with stage or hook %q", at, name, stage)
		}
		if first, exists := groups[key]; exists {
			return fmt.Errorf("%s: group %q clashes with group %q at %s", at, name, first, f.Groups[first].GroupLocation(first))
		}
		groups[key] = name
	}
	return nil
}
