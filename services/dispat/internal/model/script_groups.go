// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package model

import (
	"fmt"

	public "github.com/yohimik/dispat/pkg/models"
)

const (
	runNestedGroupFormat = "scripts.%s.group: %q is not an ordinary script of this package"
	SettleKey            = public.SettleKey
	SettleAll            = public.SettleAll
	SettleAny            = public.SettleAny
	SettleRace           = public.SettleRace
)

// IsValidSettle validates a supplied settlement value, including an override.
func IsValidSettle(value string) bool {
	return public.IsValidSettle(value)
}

// ScriptMember keeps a member's reference spelling and its own fail-fast list.
type ScriptMember struct {
	Name     string   `json:"name"`
	Commands []string `json:"commands"`
}

// ScriptSpan preserves the boundary between an ordinary sequence and a group.
// Exactly one of Commands and Members is set. Settle applies only to Members.
type ScriptSpan struct {
	Commands []string       `json:"commands,omitempty"`
	Members  []ScriptMember `json:"members,omitempty"`
	Settle   string         `json:"settle,omitempty"`
}

// ScriptGroupSettle returns the authored rule, or empty for an absent or default rule.
func (s *Space) ScriptGroupSettle(name string) string {
	_, group, _ := public.FoldLookup(s.ScriptGroups, name)
	return group.Settle
}

// ScriptGroup resolves a group in the package's final scope, in authored order.
// A provisional space may still be missing a member supplied by a package.
func (s *Space) ScriptGroup(name string) []ScriptMember {
	_, group, found := public.FoldLookup(s.ScriptGroups, name)
	if !found {
		return nil
	}
	return ResolveScriptMembers(s.Scripts, group)
}

// ResolveScriptMembers resolves script references without treating names as shell text.
func ResolveScriptMembers(scripts map[string]public.Script, group public.ScriptGroupConfig) []ScriptMember {
	members := make([]ScriptMember, 0, len(group.Members))
	for _, ref := range group.Members {
		_, commands, ok := public.FoldLookup(scripts, ref)
		if !ok {
			return nil
		}
		members = append(members, ScriptMember{Name: ref, Commands: commands})
	}
	return members
}

// RunScriptGroup resolves only this package's members. A non-nil empty result
// distinguishes a group with no local members from an ordinary script.
func (s *Space) RunScriptGroup(name string) ([]ScriptMember, error) {
	key, group, found := public.FoldLookup(s.ScriptGroups, name)
	if !found {
		return nil, nil
	}
	members := make([]ScriptMember, 0, len(group.Members))
	for _, ref := range group.Members {
		if _, _, nested := public.FoldLookup(s.ScriptGroups, ref); nested {
			return nil, fmt.Errorf(runNestedGroupFormat, key, ref)
		}
		if _, commands, ok := public.FoldLookup(s.Scripts, ref); ok {
			members = append(members, ScriptMember{Name: ref, Commands: commands})
		}
	}
	return members, nil
}
