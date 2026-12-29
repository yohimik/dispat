package app

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/rs/zerolog"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	legacyRuntimeWarning = "No runtime configured. Using the host OS for 1.11 compatibility. Configure a pinned Docker image or select runtime.type os before the next major release."
	osRuntimeWarning     = "OS execution depends on the host environment. Use a pinned Docker image for reproducible results."
	nestedOSRuntimeError = "cannot switch from Docker to the host OS during a task"
	runtimeOverrideError = "runtime must be os or docker"
)

type runtimeSelection struct {
	producesOutputs         bool
	log                     *zerolog.Logger
	runtime                 *public.Runtime
	overrides               *public.Runtimes
	script, stage, override string
}

func (s runtimeSelection) resolve() *public.Runtime {
	if s.overrides != nil {
		if _, r, ok := public.FoldLookup(s.overrides.Stages, s.stage); ok && s.stage != "" {
			return &r
		}
		if _, r, ok := public.FoldLookup(s.overrides.Scripts, s.script); ok && s.script != "" {
			return &r
		}
	}
	return s.runtime
}

type runtimeError struct{ err error }

func (r runtimeError) Run(context.Context, string, string, []string, io.Writer, io.Writer) error {
	return r.err
}

func (a *App) selectRunner(s runtimeSelection, host script.Runnerx) script.Runnerx {
	log := a.log
	if s.log != nil {
		log = *s.log
	}
	chosen := s.resolve()
	if s.override != "" && s.override != public.RuntimeOS && s.override != public.RuntimeDocker {
		return runtimeError{errors.New(runtimeOverrideError)}
	}
	if s.override == public.RuntimeDocker && (chosen == nil || chosen.Type != public.RuntimeDocker) {
		chosen = &public.Runtime{Type: public.RuntimeDocker}
	}
	if s.override != public.RuntimeOS && chosen != nil && chosen.Type == public.RuntimeDocker {
		if log := appLogAt(log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug("selected Docker runtime",
				logger.Str("script", s.script),
				logger.Str("stage", s.stage),
			)
		}
		root, shell := a.root, a.cfg.Shell
		if isolated, ok := host.(*script.ShellRunner); ok && isolated.CheckoutRoot != "" {
			root, shell = isolated.CheckoutRoot, isolated.Shell
		}
		return script.NewDockerRuntime(root, *chosen, shell, log)
	}
	if os.Getenv(script.DockerImageEnv) != "" {
		return runtimeError{errors.New(nestedOSRuntimeError)}
	}
	if chosen == nil && s.override == "" {
		a.legacyRuntimeWarning.Do(func() { logbridge.FromZerolog(log).Warn(legacyRuntimeWarning) })
	} else {
		a.osRuntimeWarning.Do(func() { logbridge.FromZerolog(log).Warn(osRuntimeWarning) })
	}
	return host
}

func (a *App) execRunner(subject Location, name, override string, log *zerolog.Logger) (script.Runnerx, error) {
	selection := runtimeSelection{log: log, runtime: a.cfg.Runtime, overrides: a.cfg.Runtimes, script: name, override: override}
	switch subject.kind {
	case kindPackage:
		pkg, err := a.discoverPackage(subject.name)
		if err != nil {
			return nil, err
		}
		selection.runtime, selection.overrides = pkg.Space.Runtime, pkg.Space.Runtimes
	case kindSpace:
		owner, err := a.resolveSpace(subject)
		if err != nil {
			return nil, err
		}
		selection.runtime, selection.overrides = owner.file.Runtime, owner.file.Runtimes
		if owner.space.Runtime != nil {
			selection.runtime = owner.space.Runtime
		}
		if overrides := owner.space.Runtimes; overrides != nil {
			if _, r, ok := public.FoldLookup(overrides.Scripts, name); ok {
				selection.runtime, selection.overrides = &r, nil
			}
		}
	}
	return a.selectRunner(selection, a.packageRunner()), nil
}

func (a *App) stageRunner(space *model.Space, stage string, host script.Runnerx) script.Runnerx {
	return a.selectRunner(runtimeSelection{runtime: space.Runtime, overrides: space.Runtimes, stage: strings.TrimSpace(stage)}, host)
}
