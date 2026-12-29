// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

// Each step of a node's ready-frame preparation and of the first node's claim
// binding resolution is one trace line, so the per-claim cost of a mode can be
// split by step from a run log.
const (
	ChoreographyStepLogField                = "step"
	readyFrameStepTraceMessage              = "ready frame step finished"
	claimBindingStepTraceMessage            = "claim binding step finished"
	ReadyFrameStepFeedState                 = "feed state read"
	ReadyFrameStepStageRequest              = "stage request derived"
	ReadyFrameStepBindings                  = "bindings resolved"
	ReadyFrameStepTemplate                  = "template bound"
	ReadyFrameStepTotal                     = "ready frame prepared"
	readyFrameStepReused                    = "ready frame reused"
	readyFrameStepCarrierRead               = "prepared carrier read"
	readyFrameStepSnapshotParents           = "snapshot parents checked"
	readyFrameStepBindingImport             = "binding inputs imported"
	ClaimBindingStepFeedState               = "feed state read"
	ClaimBindingStepStageRequest            = "stage request derived"
	claimBindingStepTotal                   = "bindings resolved"
	claimBindingStepCarrierRead             = "prepared carrier read"
	claimBindingStepPreparation             = "inputs captured and bound"
	claimBindingStepCarrierWrite            = "prepared carrier written"
	claimBindingStepPinned                  = "pinned inputs bound"
	choreographyStepTraceUnnamedTaskMessage = ""
)

// ChoreographyStepTrace writes the step lines of one task's preparation.
type ChoreographyStepTrace struct {
	log     zerolog.Logger
	message string
	run     string
	task    string
}

// NewReadyFrameStepTrace traces a node's ready-frame preparation of one task.
func NewReadyFrameStepTrace(log zerolog.Logger, run, task string) ChoreographyStepTrace {
	return ChoreographyStepTrace{log: log, message: readyFrameStepTraceMessage, run: run, task: task}
}

// NewClaimBindingStepTrace traces the first node's binding resolution for one
// proposed claim.
func NewClaimBindingStepTrace(log zerolog.Logger, run, task string) ChoreographyStepTrace {
	return ChoreographyStepTrace{log: log, message: claimBindingStepTraceMessage, run: run, task: task}
}

// Finish writes one step that began at started.
func (t ChoreographyStepTrace) Finish(step string, started time.Time) {
	if t.message == choreographyStepTraceUnnamedTaskMessage {
		return
	}
	if outputLog := executionLogger(t.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(t.message,
			logger.Str(ChoreographyRunLogField, t.run),
			logger.Str(ChoreographyTaskLogField, t.task),
			logger.Str(ChoreographyStepLogField, step),
			logger.Duration(ChoreographyTookLogField, time.Since(started)))
	}
}
