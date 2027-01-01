// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/minerstage"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

var errGroupedStageRunnerUnavailable = errors.New("grouped miner stage execution is unavailable")

func prepareGroupedMiningStage(ctx context.Context, root string, job Work, limits script.MinerLimits,
	listings script.MinerListings, log zerolog.Logger) ([]minerstage.Phase, error) {
	return buildGroupedMiningStage(job, listings, func(view script.MinerListings) (script.Runnerx, error) {
		runner := script.NewMinerDockerRuntime(root, models.Runtime{Type: models.RuntimeDocker, Image: job.Manifest}, nil, log, limits)
		runner.SetMinerListings(view)
		return runner, runner.Validate(ctx)
	})
}

func buildGroupedMiningStage(job Work, listings script.MinerListings,
	prepare func(script.MinerListings) (script.Runnerx, error)) ([]minerstage.Phase, error) {
	var result []minerstage.Phase
	for _, part := range []struct {
		phase script.MinerStagePhase
		spans []model.ScriptSpan
	}{
		{phase: script.MinerStageBefore, spans: job.BeforeSpans},
		{phase: script.MinerStageCommand, spans: job.CommandSpans},
		{phase: script.MinerStageAfter, spans: job.AfterSpans},
	} {
		if len(part.spans) == 0 {
			continue
		}
		view, stage, err := listings.ForStagePhase(part.phase)
		if err != nil {
			return nil, err
		}
		runner, err := prepare(view)
		if err != nil {
			return nil, err
		}
		result = append(result, minerstage.Phase{Stage: stage, Spans: part.spans, Runner: runner})
	}
	return result, nil
}

func (p preparedRun) runGroupedStage(ctx context.Context, env []string, logs *boundedBuffer,
	checkStorage func() error) (outcome, error) {
	if len(p.stage) == 0 {
		return outcome{}, errGroupedStageFrame
	}
	if p.groupedRunner == nil {
		return outcome{}, errGroupedStageRunnerUnavailable
	}
	state := &minedGroupState{logs: logs, checkStorage: checkStorage}
	phases := slices.Clone(p.stage)
	for i := range phases {
		phases[i].Runner = minedGroupRunner{runner: phases[i].Runner, state: state}
	}
	commandErr := p.groupedRunner(ctx, minerstage.Request{
		Dir: p.workdir, CaptureDir: filepath.Dir(p.root), Task: p.job.Task, Env: env, Phases: phases,
	})
	if state.failure != nil {
		return outcome{}, state.failure
	}
	if errors.Is(commandErr, script.ErrProcessGroupUnsettled) {
		return outcome{}, script.ErrProcessGroupUnsettled
	}
	result := outcome{Success: commandErr == nil, Log: logs.String()}
	if result.Success {
		files, err := collect(p.root, p.job.Outputs)
		if err != nil {
			return outcome{}, err
		}
		result.Artifacts = files
	}
	return result, nil
}

// Every use is under one shared group slot, or after the group has drained.
type minedGroupState struct {
	logs         *boundedBuffer
	checkStorage func() error
	failure      error
}

type minedGroupRunner struct {
	runner script.Runnerx
	state  *minedGroupState
}

func (r minedGroupRunner) Run(ctx context.Context, dir, command string, env []string, _, _ io.Writer) error {
	state := r.state
	if state.failure != nil {
		return state.failure
	}
	if err := state.checkStorage(); err != nil {
		state.failure = err
		return err
	}
	commandErr := r.runner.Run(ctx, dir, command, env, state.logs, state.logs)
	if storageErr := state.checkStorage(); storageErr != nil {
		state.failure = errors.Join(commandErr, storageErr)
		return state.failure
	}
	if errors.Is(commandErr, script.ErrProcessGroupUnsettled) {
		state.failure = commandErr
	}
	return commandErr
}
