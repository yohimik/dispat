// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The log vocabulary of the distributed modes. Fields name safe identifiers
// only: no command text, environment or secret ever reaches these lines, and
// a hybrid first-only task is named by its task identity, never its command.
const (
	ChoreographyRunLogField  = "run"
	ChoreographyTaskLogField = "task"
	// ChoreographyWorkerLogField names another node; `node` is always the
	// writer of the line.
	ChoreographyWorkerLogField  = "worker"
	ChoreographyAttemptLogField = "attempt"
	ChoreographyPickupLogField  = "pickup"
	// ChoreographyProposalLogField names the claim proposal a first node's
	// decision answers, so a proposal sent again after a lost reply is
	// told apart from a new one.
	ChoreographyProposalLogField       = "proposal"
	ChoreographyReasonLogField         = "reason"
	ChoreographyModeLogField           = "distributionMode"
	ChoreographySegmentLogField        = "segment"
	ChoreographyPlacementLogField      = "placement"
	ChoreographyDeadlineLogField       = "deadline"
	choreographyLivenessCutoffLogField = "livenessCutoff"
	ChoreographyFilesLogField          = "files"
	ChoreographyBytesLogField          = "bytes"
	ChoreographyTookLogField           = "took"
	choreographyClaimAcceptedMessage   = "claim accepted"
	choreographyClaimRefusedMessage    = "claim refused"
	choreographyClaimProposedMessage   = "claim proposed"
	choreographyStaleRefreshMessage    = "a stale claim refusal forces a refresh of the signed feed before new selection"
	choreographyContactLostMessage     = "pickup contact lost; a successor may claim the task"
	choreographyNoClaimExpiredMessage  = "no eligible node claimed the task before its admission deadline"
	choreographyRunJoinedMessage       = "choreographer joined run"
	choreographyResultPackedMessage    = "result packed"
	choreographyFirstOnlyEffectMessage = "first-only effect evaluated"
	choreographyPrerequisitesLogField  = "prerequisites"
	choreographyJoinLateLogField       = "late"
)
