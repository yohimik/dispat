// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package chainprofile

import "time"

// LegacyDiscoveryLookbackBlocks is the history span for an initial Sonic discovery scan.
const LegacyDiscoveryLookbackBlocks = 2048

// MiningTiming is the immutable timing policy used by the local mining paths.
// Contract reads still supply a particular job's cutoffs and the evidence
// required to act on them.
type MiningTiming struct {
	PollInterval, DutyInterval, BondedPollInterval time.Duration
	ReceiptPollInterval                            time.Duration
	ScanConfirmations, DutyLookbackBlocks          uint64
	DiscoveryLookbackBlocks, SeedLookupBlocks      uint64
	AppealWindow                                   time.Duration
	Job                                            JobTiming
}

// JobTiming describes deployment limits and client budgets alongside them.
type JobTiming struct {
	MaximumTimeout, MaximumLifetime                  time.Duration
	MinimumChallengeWindow, MaximumChallengeWindow   time.Duration
	MinimumDisclosureWindow, MaximumDisclosureWindow time.Duration
	DefaultChallengeWindow, DefaultDisclosureWindow  time.Duration
	AcceptanceWindow, DeadlineBuffer                 time.Duration
	CommitMargin, JurorCommitMargin                  time.Duration
	FallbackDelay, FallbackRankStep, ExpiryMargin    time.Duration
	DependableBondAge                                time.Duration
}

func legacyJobTiming() JobTiming {
	return JobTiming{
		MaximumTimeout: 24 * time.Hour, MaximumLifetime: 7 * 24 * time.Hour,
		MinimumChallengeWindow: time.Hour, MaximumChallengeWindow: 72 * time.Hour,
		MinimumDisclosureWindow: 10 * time.Minute, MaximumDisclosureWindow: 24 * time.Hour,
		DefaultChallengeWindow: time.Hour, DefaultDisclosureWindow: 15 * time.Minute,
		AcceptanceWindow: time.Minute, DeadlineBuffer: 5 * time.Minute,
		CommitMargin: 30 * time.Second, JurorCommitMargin: 10 * time.Minute,
		FallbackDelay: 30 * time.Second, FallbackRankStep: 15 * time.Second, ExpiryMargin: 20 * time.Second,
		DependableBondAge: 72 * time.Hour,
	}
}

// MiningTiming returns the selected timing with no legacy substitution.
// Verified profiles carry the network settings and the supported deployment
// fills JobTiming from its version's description.
func (p Profile) MiningTiming() MiningTiming {
	return MiningTiming{
		PollInterval: p.Timing.PollInterval, DutyInterval: p.Timing.DutyInterval,
		BondedPollInterval: p.Timing.BondedPollInterval, ReceiptPollInterval: p.Timing.ReceiptPollInterval,
		ScanConfirmations: p.Timing.ScanConfirmations, DutyLookbackBlocks: p.Timing.DutyLookbackBlocks,
		DiscoveryLookbackBlocks: p.Timing.DiscoveryLookbackBlocks, SeedLookupBlocks: p.Seed.LookupBlocks,
		AppealWindow: p.Seed.AppealWindow, Job: p.JobTiming,
	}
}
