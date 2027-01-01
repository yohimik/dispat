// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"

	"github.com/yohimik/dispat/services/dispat/internal/minerstage"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

// RunMinedStage executes one miner pickup's phases within its reserved slot.
func RunMinedStage(ctx context.Context, request minerstage.Request) error {
	group := NewGroupExecution(1)
	var commandErr error
	for _, phase := range request.Phases {
		sequence := Sequence{
			Runner: phase.Runner, Dir: request.Dir, Stage: phase.Stage, ScriptGroups: phase.Spans,
			GroupExecution: group, Env: request.Env, FailFast: true, OutputCaptureDir: request.CaptureDir,
		}
		commandErr = sequence.RunDiscardingOutputs(ctx, request.Task+":"+phase.Stage)
		if commandErr != nil {
			break
		}
	}
	group.Wait()
	if group.IsUnsettled() {
		return script.ErrProcessGroupUnsettled
	}
	return commandErr
}
