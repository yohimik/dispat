// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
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
	a.log.Info().Str(execution.ChoreographyRunLogField, c.Run).Int(choreographyTasksLogField, len(tasks)).
		Int(choreographyRefsLogField, refs).Dur(execution.ChoreographyTookLogField, took).
		Msg(choreographyGraphInitializedMessage)
	if len(segments) != choreographyNoEntriesCount {
		a.log.Debug().Str(execution.ChoreographyRunLogField, c.Run).Int(choreographyCompiledLogField, compiled).
			Int(choreographyInterpretedLogField, interpreted).Msg(choreographyHybridPartitionMessage)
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
	a.log.Info().Str(execution.ChoreographyRunLogField, c.Run).Str(execution.ChoreographyModeLogField, c.Mode).
		Int(choreographyNodesLogField, len(c.ChoreographyNodes())).Int(choreographyLateJoinLogField, late).
		Int(choreographyMaxAttemptsLogField, c.JoinPolicy.MaxAttempts).Msg(choreographyRunStartedMessage)
}
