// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"maps"
	"slices"
	"strings"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	runtimePreviewMessage = "configured runtime"
	runtimePreviewStage   = "stage"
	runtimePreviewScript  = "script"
)

// Group by the fields safe to display. Build targets may differ even when
// the image is shared. Arguments, secret references and paths stay private.
type runtimePreview struct {
	kind, image string
	build       bool
}

func previewOf(selected public.Runtime) runtimePreview {
	if selected.Build != nil {
		return runtimePreview{kind: selected.Type, image: selected.Build.Image, build: true}
	}
	return runtimePreview{kind: selected.Type, image: selected.Image}
}

// Status describes existing declarations only. Resolving mutable tags here
// would require network access during a read-only planning command.
func (a *App) previewRuntimes(pl *plan.Plan) {
	for _, name := range pl.Order {
		rel := pl.Releases[name]
		if rel.Deselected {
			continue
		}
		space := rel.Pkg.Space
		if space.Runtime != nil {
			a.previewRuntime(name, "", nil, previewOf(*space.Runtime))
		}
		if overrides := space.Runtimes; overrides != nil {
			a.previewOverrides(name, runtimePreviewStage, overrides.Stages)
			a.previewOverrides(name, runtimePreviewScript, overrides.Scripts)
		}
	}
}

func (a *App) previewOverrides(pkg, scope string, overrides map[string]public.Runtime) {
	groups := make(map[runtimePreview][]string)
	var order []runtimePreview
	for _, name := range slices.Sorted(maps.Keys(overrides)) {
		selected := previewOf(overrides[name])
		if _, ok := groups[selected]; !ok {
			order = append(order, selected)
		}
		groups[selected] = append(groups[selected], name)
	}
	for _, selected := range order {
		a.previewRuntime(pkg, scope, groups[selected], selected)
	}
}

func (a *App) previewRuntime(pkg, scope string, names []string, selected runtimePreview) {
	fields := []logger.Field{logger.Str("package", pkg), logger.Str("runtime", selected.kind)}
	if len(names) == 1 {
		fields = append(fields, logger.Str(scope, names[0]))
	} else if len(names) > 1 {
		fields = append(fields, logger.Strs(scope+"s", names))
	}
	if selected.build {
		fields = append(fields, logger.Bool("buildx", true))
	}
	if selected.image != "" {
		fields = append(fields, logger.Str("image", selected.image), logger.Bool("pinned", strings.Contains(selected.image, dockerReferenceDelimiter)))
	}
	logbridge.FromZerolog(a.log).Info(runtimePreviewMessage, fields...)
}
