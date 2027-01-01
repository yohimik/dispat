// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	public "github.com/yohimik/dispat/pkg/models"
)

// Validate in selection and declaration order before scheduling anything.
// A group reference may be absent from an individual package. It must still
// name an ordinary script somewhere in this window. An empty window reaches
// no groups and keeps the ordinary successful no-op.
func (w *scriptWork) checkRunScriptGroups(covered []string) error {
	checked := make(map[string]bool)
	for _, pkg := range covered {
		space := w.covered[pkg].Pkg.Space
		_, group, grouped := public.FoldLookup(space.ScriptGroups, w.name)
		if !grouped {
			continue
		}
		if _, err := space.RunScriptGroup(w.name); err != nil {
			return err
		}
		for _, ref := range group.Members {
			if checked[ref] {
				continue
			}
			for _, candidate := range covered {
				if _, _, found := public.FoldLookup(w.covered[candidate].Pkg.Space.Scripts, ref); found {
					checked[ref] = true
					break
				}
			}
			if !checked[ref] {
				return w.app.unknownRunScript(ref)
			}
		}
	}
	return nil
}
