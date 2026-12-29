// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	configuredExecutionRunOnLogField    = "runOn"
	configuredExecutionLogMessage       = "configured execution"
	choreographyRunStartedMessage       = "distributed run started"
	choreographyGraphInitializedMessage = "task graph initialized"
	choreographyHybridPartitionMessage  = "hybrid partition bound"
	choreographyPlanDerivedMessage      = "plan independently derived"
	choreographyTasksLogField           = "tasks"
	choreographyRefsLogField            = "refs"
	choreographyNodesLogField           = "nodes"
	choreographyLateJoinLogField        = "lateJoin"
	choreographyMaxAttemptsLogField     = "maxAttempts"
	choreographyCompiledLogField        = "compiled"
	choreographyInterpretedLogField     = "interpreted"
	choreographyPlanDigestLogField      = "planDigest"
	choreographyGraphDigestLogField     = "graphDigest"
	choreographyMaterializedLogField    = "materialized"
	choreographyPrerequisitesLogField   = "prerequisites"
	choreographyFirstOnlyEffectMessage  = "first-only effect evaluated"
)

// logChoreographyGraphInitialized reports the settled task refs, and in hybrid
// the partition the descriptors fixed, which the summary repeats per task.
func (a *App) logChoreographyGraphInitialized(c *execution.Coordinator,
	tasks []execution.ChoreographyTaskSpec, took time.Duration) {
	refs := choreographyNoEntriesCount
	compiled, interpreted := choreographyNoEntriesCount, choreographyNoEntriesCount
	segments := make(map[string]string, len(tasks))
	for _, task := range tasks {
		if !task.Virtual {
			refs++
		}
		switch task.HybridSegment {
		case execution.HybridCompiledSegmentName:
			compiled++
		case execution.HybridInterpretedSegmentName:
			interpreted++
		default:
			continue
		}
		segments[task.Task] = task.HybridSegment
	}
	a.choreographySegments = segments
	logbridge.FromZerolog(a.log).Info(choreographyGraphInitializedMessage,
		logger.Str(execution.ChoreographyRunLogField, c.Run),
		logger.Int(choreographyTasksLogField, len(tasks)),
		logger.Int(choreographyRefsLogField, refs),
		logger.Duration(execution.ChoreographyTookLogField, took),
	)
	if len(segments) != choreographyNoEntriesCount {
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(choreographyHybridPartitionMessage,
				logger.Str(execution.ChoreographyRunLogField, c.Run),
				logger.Int(choreographyCompiledLogField, compiled),
				logger.Int(choreographyInterpretedLogField, interpreted),
			)
		}
	}
}

// logChoreographyRunStarted is the first line that names the mode a run
// executes in, once its graph and broker are ready for claims.
func (a *App) logChoreographyRunStarted(c *execution.Coordinator) {
	late := choreographyNoEntriesCount
	for _, node := range c.JoinPolicy.Authorized {
		if node.LateJoin {
			late++
		}
	}
	logbridge.FromZerolog(a.log).Info(choreographyRunStartedMessage,
		logger.Str(execution.ChoreographyRunLogField, c.Run),
		logger.Str(execution.ChoreographyModeLogField, c.Mode),
		logger.Int(choreographyNodesLogField, len(c.ChoreographyNodes())),
		logger.Int(choreographyLateJoinLogField, late),
		logger.Int(choreographyMaxAttemptsLogField, c.JoinPolicy.MaxAttempts),
	)
}
