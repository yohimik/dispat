// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const appReleasedJSONLogs = `{"level":"trace","consumer":"docs","provider":"core","kind":"devDependencies","time":"2026-12-25T10:20:30.1234567Z","message":"dependency edge"}
{"level":"info","run":"run-1","tasks":2,"refs":1,"took":1.5,"time":"2026-12-25T10:20:30.1234567Z","message":"task graph initialized"}
{"level":"debug","run":"run-1","compiled":1,"interpreted":1,"time":"2026-12-25T10:20:30.1234567Z","message":"hybrid partition bound"}
{"level":"info","package":"docs","runtime":"docker","stages":["build","test"],"buildx":true,"image":"node@sha256:abcd","pinned":true,"time":"2026-12-25T10:20:30.1234567Z","message":"configured runtime"}
{"level":"warn","tag":"dispat-release-lock","remote":"https://REDACTED@example.invalid/repo?REDACTED#REDACTED","time":"2026-12-25T10:20:30.1234567Z","message":"the release lock is not read back before each publication: commit.verify is off for this remote, so a publication cannot be withheld when another run has taken the lock over"}
{"level":"error","run":"run-1","error":"disk is full","time":"2026-12-25T10:20:30.1234567Z","message":"recording completed retirement"}
`

const appReleasedPrettyLogs = `10:20:30 TRC dependency edge consumer=docs kind=devDependencies provider=core
10:20:30 INF task graph initialized refs=1 run=run-1 tasks=2 took=1.5
10:20:30 DBG hybrid partition bound compiled=1 interpreted=1 run=run-1
10:20:30 INF configured runtime buildx=true image=node@sha256:abcd package=docs pinned=true runtime=docker stages=["build","test"]
10:20:30 WRN the release lock is not read back before each publication: commit.verify is off for this remote, so a publication cannot be withheld when another run has taken the lock over remote=https://REDACTED@example.invalid/repo?REDACTED#REDACTED tag=dispat-release-lock
10:20:30 ERR recording completed retirement error="disk is full" run=run-1
`

func TestAppReleasedLogFormatsGolden(t *testing.T) {
	oldTime, oldFormat := zerolog.TimestampFunc, zerolog.TimeFieldFormat
	zerolog.TimestampFunc = func() time.Time {
		return time.Date(2026, time.December, 25, 10, 20, 30, 123456700, time.UTC)
	}
	zerolog.TimeFieldFormat = time.RFC3339Nano
	t.Cleanup(func() {
		zerolog.TimestampFunc, zerolog.TimeFieldFormat = oldTime, oldFormat
	})
	t.Run("json", func(t *testing.T) {
		var output bytes.Buffer
		renderAppLogs(zerolog.New(&output).Level(zerolog.TraceLevel).With().Timestamp().Logger())
		require.Equal(t, appReleasedJSONLogs, output.String())
	})
	t.Run("pretty", func(t *testing.T) {
		var output bytes.Buffer
		sink := zerolog.ConsoleWriter{Out: &output, NoColor: true, TimeFormat: "15:04:05", TimeLocation: time.UTC}
		renderAppLogs(zerolog.New(sink).Level(zerolog.TraceLevel).With().Timestamp().Logger())
		require.Equal(t, appReleasedPrettyLogs, output.String())
	})
}

func renderAppLogs(log zerolog.Logger) {
	app := &App{cfg: &config.File{}, log: log}
	app.logWorkspace(nil, []model.Dependency{
		{Consumer: "docs", Provider: "core", Kind: model.KindDevDependencies},
	}, nil)
	app.logChoreographyGraphInitialized(&execution.Coordinator{Run: "run-1"}, []execution.ChoreographyTaskSpec{
		{Task: "core:build", HybridSegment: execution.HybridCompiledSegmentName},
		{Task: "docs:publish", HybridSegment: execution.HybridInterpretedSegmentName, Virtual: true},
	}, 1500*time.Microsecond)
	app.previewRuntime("docs", runtimePreviewStage, []string{"build", "test"},
		runtimePreview{kind: "docker", image: "node@sha256:abcd", build: true})
	warnOwnershipUnverified(log, "https://fixture:synthetic-token@example.invalid/repo?secret=fixture#private")
	app.retirementWriteFailure("run-1", "recording completed retirement", errors.New("disk is full"))
}

var appLogAllocationDependencies = []model.Dependency{
	{Consumer: "docs", Provider: "core", Kind: model.KindDevDependencies},
	{Consumer: "cli", Provider: "core", Kind: model.KindOptionalDependencies},
}

func TestAppDisabledWorkspaceLogsDoNotAllocate(t *testing.T) {
	t.Run("disabled debug", func(t *testing.T) {
		var output bytes.Buffer
		app := &App{log: zerolog.New(&output).Level(zerolog.InfoLevel), cfg: &config.File{}}
		allocations := testing.AllocsPerRun(1000, func() {
			app.logWorkspace(nil, appLogAllocationDependencies, nil)
		})
		require.Zero(t, allocations)
		require.Empty(t, output.String())
	})
	t.Run("disabled trace with debug enabled", func(t *testing.T) {
		var output bytes.Buffer
		app := &App{log: zerolog.New(&output).Level(zerolog.DebugLevel), cfg: &config.File{}}
		common := testing.AllocsPerRun(1000, func() {
			app.logWorkspace(nil, nil, nil)
		})
		withTraceSites := testing.AllocsPerRun(1000, func() {
			app.logWorkspace(nil, appLogAllocationDependencies, nil)
		})
		t.Logf("debug prologue: %.0f allocations; with disabled trace sites: %.0f allocations", common, withTraceSites)
		require.Zero(t, withTraceSites-common)
		require.Empty(t, output.String())
	})
}

func BenchmarkAppDisabledWorkspaceLogs(b *testing.B) {
	for _, test := range []struct {
		name  string
		level zerolog.Level
		deps  []model.Dependency
	}{
		{name: "debug disabled", level: zerolog.InfoLevel, deps: appLogAllocationDependencies},
		{name: "debug prologue", level: zerolog.DebugLevel},
		{name: "trace disabled", level: zerolog.DebugLevel, deps: appLogAllocationDependencies},
	} {
		b.Run(test.name, func(b *testing.B) {
			var output bytes.Buffer
			app := &App{log: zerolog.New(&output).Level(test.level), cfg: &config.File{}}
			b.ReportAllocs()
			for b.Loop() {
				app.logWorkspace(nil, test.deps, nil)
			}
		})
	}
}
