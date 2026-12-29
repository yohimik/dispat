// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

// WorkCommitment binds a job to the signed offer and its policy, and
// identifies a single partition and attempt of a logical task.
type WorkCommitment struct {
	Run, Task, Policy Digest
	Partition         int
	Attempt           int
}

// JobPolicy holds admission and challenge terms that an adapter commits to
// when posting a job. Durations are expressed in whole seconds on the offer.
type JobPolicy struct {
	MinimumReputation int
	StakeMultiple     int
	ChallengeSeconds  int
	DisclosureSeconds int
}
