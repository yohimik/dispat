// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	inputIdentityPinnedMessage        = "input identity is the pinned source snapshots"
	inputIdentityPreparedMessage      = "input identity is prepared by the first node"
	inputIdentityReasonLogField       = "reason"
	inputIdentityNativeWriterLogField = "nativeWriter"
	inputIdentityPinnedReason         = "no native writer in the graph"
)

// bindNewRunInputIdentity marks a new run's graph with the input identity the
// protocol this binary signs for the run's mode implies (§28.3).
func bindNewRunInputIdentity(coordinator *execution.Coordinator, specs []execution.ChoreographyTaskSpec) {
	execution.NewRunDistributionPolicy(execution.DistributionMode(coordinator.Mode)).BindInputIdentity(specs)
}

// logRunInputIdentity says once, when an interpretation run's graph is fixed,
// which input identity its tasks use and why.
func (a *App) logRunInputIdentity(coordinator *execution.Coordinator, specs []execution.ChoreographyTaskSpec) {
	policy := execution.NewRunDistributionPolicy(execution.DistributionMode(coordinator.Mode))
	if !policy.IsInterpreted() {
		return
	}
	if policy.IsInputIdentityPinned(specs) {
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(inputIdentityPinnedMessage,
				logger.Str(execution.ChoreographyRunLogField, coordinator.Run),
				logger.Str(inputIdentityReasonLogField, inputIdentityPinnedReason),
			)
		}
		return
	}
	writer, _ := execution.FindChoreographyNativeWriter(specs)
	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(inputIdentityPreparedMessage,
			logger.Str(execution.ChoreographyRunLogField, coordinator.Run),
			logger.Str(inputIdentityNativeWriterLogField, writer),
		)
	}
}

// bindSignedInputIdentity marks recomputed specs with the input identity the
// signed bootstrap implies, for a peer or a resumed run.
func bindSignedInputIdentity(bootstrap execution.RunBootstrap, specs []execution.ChoreographyTaskSpec) error {
	policy, err := execution.NewDistributionPolicy(bootstrap)
	if err != nil {
		return err
	}
	policy.BindInputIdentity(specs)
	return nil
}
