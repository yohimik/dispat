// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

// Existing test fixtures use these names when constructing legacy deadlines.
var (
	dutyInterval            = legacyMiningTiming.DutyInterval
	appealWindow            = legacyMiningTiming.AppealWindow
	jurorCommitMargin       = legacyMiningTiming.Job.JurorCommitMargin
	deadlineBuffer          = legacyMiningTiming.Job.DeadlineBuffer
	acceptanceWindow        = legacyMiningTiming.Job.AcceptanceWindow
	bondedDisclosureWindow  = legacyMiningTiming.Job.DefaultDisclosureWindow
	settlementFallbackDelay = legacyMiningTiming.Job.FallbackDelay
	settlementRankStep      = legacyMiningTiming.Job.FallbackRankStep
	settlementExpiryMargin  = legacyMiningTiming.Job.ExpiryMargin
)
