// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"maps"
	"strings"

	"github.com/rs/zerolog"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	missingRuntimeImageError = "execution: Docker runtime requires an image or Buildx target"
	invalidRuntimePinError   = "execution: signed Docker pin does not match the selected image"
	runtimePinnedWarning     = "Pinned a mutable Docker image for this run. Use dispat compute docker --write to keep this digest."
)

// Only the first node resolves mutable tags. A peer recomputes policy from
// the pinned sources, accepting only a digest of the same image reference.
type runtimePins struct {
	images  map[string]string
	resolve imageResolver
	log     zerolog.Logger
}

func (a *App) newRuntimePins() runtimePins {
	return runtimePins{images: make(map[string]string), resolve: script.ResolveDockerImage, log: a.log}
}

func (p runtimePins) pin(ctx context.Context, selected public.Runtime) (public.Runtime, error) {
	image := selected.Image
	if selected.Build != nil {
		image = selected.Build.Image
	}
	if strings.Contains(image, dockerReferenceDelimiter) {
		return selected, script.ValidateDockerPin(image)
	}
	pinned, ok := p.images[image]
	if !ok && p.resolve != nil {
		var err error
		pinned, err = p.resolve(ctx, image)
		if err != nil {
			return selected, err
		}
		p.images[image] = pinned
		logbridge.FromZerolog(p.log).Warn(runtimePinnedWarning,
			logger.Str("image", pinned),
		)
	}
	if !strings.HasPrefix(pinned, image+dockerReferenceDelimiter) || script.ValidateDockerPin(pinned) != nil {
		return selected, errors.New(invalidRuntimePinError)
	}
	if selected.Build != nil {
		build := *selected.Build
		build.Image = pinned
		selected.Build = &build
	} else {
		selected.Image = pinned
	}
	return selected, nil
}

// Copy policy before applying run-only overrides. A package can inherit the
// same configuration maps and BuildKit definition as many siblings.
func (p runtimePins) apply(ctx context.Context, pkg *model.Package, stages []string, name, override string) error {
	if override != "" && override != public.RuntimeOS && override != public.RuntimeDocker {
		return errors.New(runtimeOverrideError)
	}
	space := *pkg.Space
	var overrides public.Runtimes
	if space.Runtimes != nil {
		overrides = *space.Runtimes
	}
	variants := overrides.Stages
	if name != "" {
		variants = overrides.Scripts
	}
	changed := false
	for _, stage := range stages {
		chosen := execution.RuntimeForPart(&space, stage, name)
		if override == public.RuntimeOS {
			chosen = &public.Runtime{Type: public.RuntimeOS}
		} else if chosen == nil || chosen.Type != public.RuntimeDocker {
			if override == public.RuntimeDocker {
				return errors.New(missingRuntimeImageError)
			}
			continue
		}
		selected := *chosen
		if chosen.Type == public.RuntimeDocker {
			var err error
			selected, err = p.pin(ctx, *chosen)
			if err != nil {
				return err
			}
		}
		if !changed {
			variants = maps.Clone(variants)
			if variants == nil {
				variants = make(map[string]public.Runtime)
			}
			changed = true
		}
		key := stage
		if name != "" {
			key = name
		}
		if original, _, ok := public.FoldLookup(variants, key); ok {
			key = original
		}
		variants[key] = selected
	}
	if changed {
		if name != "" {
			overrides.Scripts = variants
		} else {
			overrides.Stages = variants
		}
		space.Runtimes = &overrides
		pkg.Space = &space
	}
	return nil
}

func (p runtimePins) release(ctx context.Context, compiled *release.CompiledTaskGraph) error {
	for _, task := range compiled.TaskShapes() {
		if task.Virtual {
			continue
		}
		request, err := compiled.CompileFrameTemplate(task.ID)
		if err != nil {
			// Internal first-node actions have no command frame. Template compilation
			// remains responsible for refusing a missing delegable frame.
			continue
		}
		if err := p.apply(ctx, request.Release.Pkg, execution.FrameStages(request), "", ""); err != nil {
			return err
		}
	}
	return nil
}

func (p runtimePins) sweep(ctx context.Context, work *scriptWork, covered []string) error {
	for _, rel := range work.resolveReachedReleases(covered) {
		if members, _ := rel.Pkg.Space.RunScriptGroup(work.name); len(members) != 0 {
			for _, member := range members {
				if err := p.apply(ctx, rel.Pkg, []string{"run:" + member.Name}, member.Name, work.runtime); err != nil {
					return err
				}
			}
			continue
		}
		if err := p.apply(ctx, rel.Pkg, []string{work.stage()}, work.name, work.runtime); err != nil {
			return err
		}
	}
	return nil
}
