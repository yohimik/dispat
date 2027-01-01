// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"fmt"
	"maps"

	public "github.com/yohimik/dispat/pkg/models"
)

const (
	scriptGroupNestedFormat  = "%s%s.group: %q is not an ordinary script of this package"
	scriptGroupMissingFormat = "%s%s.group references unknown script %q (%s)"
	scriptGroupEmptyFormat   = "%s%s.group contains an empty script reference"
)

// Both representations belong to one namespace. Replacing a group with a
// command drops the entire declaration, even across a change of case.
func overlayScriptBindings(base, over public.ScriptBindings) public.ScriptBindings {
	merged := public.ScriptBindings{Scripts: overlayScripts(base.Scripts, over.Scripts)}
	if len(base.Groups)+len(over.Groups) == 0 {
		return merged
	}
	merged.Groups = maps.Clone(base.Groups)
	if merged.Groups == nil {
		merged.Groups = make(map[string]public.ScriptGroupConfig, len(over.Groups))
	}
	for name := range over.Scripts {
		if prior, ok := foldKey(merged.Groups, name); ok {
			delete(merged.Groups, prior)
		}
	}
	for name, group := range over.Groups {
		if prior, ok := foldKey(merged.Scripts, name); ok {
			delete(merged.Scripts, prior)
		}
		if prior, ok := foldKey(merged.Groups, name); ok {
			delete(merged.Groups, prior)
		}
		merged.Groups[name] = group
	}
	return merged
}

func (s scriptScope) checkGroup(name string, group public.ScriptGroupConfig, prefix string) error {
	return s.checkGroupAt("scripts."+name, group, prefix)
}

func (s scriptScope) checkGroupAt(name string, group public.ScriptGroupConfig, prefix string) error {
	for _, ref := range group.Members {
		if ref == "" {
			return fmt.Errorf(scriptGroupEmptyFormat, prefix, name)
		}
		if _, _, nested := public.FoldLookup(s.Groups, ref); nested {
			return fmt.Errorf(scriptGroupNestedFormat, prefix, name, ref)
		}
		if _, _, found := public.FoldLookup(s.Scripts, ref); !found {
			return fmt.Errorf(scriptGroupMissingFormat, prefix, name, ref, s.hint)
		}
	}
	return nil
}
