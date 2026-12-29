// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package chainprofile

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func explicitProfile() Profile {
	p := LegacySonic()
	p.Timing.MinBlockInterval = time.Second
	p.Timing.MaxBlockInterval = 2 * time.Second
	p.Timing.FinalityBound = 20 * time.Second
	p.Timing.Windows = []Window{{Name: "accept", Duration: 61 * time.Second, Observation: 20 * time.Second, Action: 40 * time.Second}}
	p.Seed.DrawBlockBudget = 62
	p.Seed.DrawActionBudget = 40 * time.Second
	p.Seed.Reconcile = 30 * time.Second
	p.Seed.ProofRetention = 27*time.Hour + time.Minute
	return p
}

func TestProfileLegacyTermsAndVerifiedFixtures(t *testing.T) {
	legacy := LegacySonic()
	require.Equal(t, Asset{ID: "native", Symbol: "S", Decimals: 18}, legacy.PaymentAsset)
	require.Equal(t, 2*time.Second, legacy.Timing.PollInterval)
	require.Equal(t, uint64(64), legacy.Timing.ScanConfirmations)
	require.Equal(t, uint64(256), legacy.Seed.LookupBlocks)
	require.Equal(t, "2000000000000000000", legacy.Economics.MinimumBondedGross)
	require.Equal(t, "1100000000000000000", legacy.Economics.MinimumJurorBond, "DispatStake.MINIMUM_JUROR_BOND is 1.1 ether")
	require.Equal(t, "100000000000000000", legacy.Economics.MinimumFee, "DispatMarketplace.MINIMUM_JUROR_FEE_WEI is 0.1 ether")
	require.ErrorContains(t, legacy.Validate(), "chain timing")

	profile := explicitProfile()
	require.NoError(t, profile.Validate())
	profile.PaymentAsset = Asset{ID: "stable", Symbol: "USDC", Decimals: 6}
	profile.Economics.MinimumFee = "100000"
	profile.Economics.MinimumJurorBond = "100000"
	profile.Economics.MinimumBondedGross = "2000000"
	require.NoError(t, profile.Validate(), "a separately identified six-decimal asset can use exact base-unit floors")
	profile.Economics.CommissionBPS = 0
	require.NoError(t, profile.Validate(), "fee-free commission does not disable a positive juror fee floor")
}

func TestProfileWindowAndSeedBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, failure string
		change        func(*Profile)
	}{
		{"missing window", "authority-bearing", func(p *Profile) { p.Timing.Windows = nil }},
		{"duplicate window", "duplicate window", func(p *Profile) { p.Timing.Windows = append(p.Timing.Windows, p.Timing.Windows[0]) }},
		{"exclusive 20+40 cutoff", "before its cutoff", func(p *Profile) { p.Timing.Windows[0].Duration = 60 * time.Second }},
		{"observation shorter than finality", "before its cutoff", func(p *Profile) { p.Timing.Windows[0].Observation-- }},
		{"no action time", "before its cutoff", func(p *Profile) { p.Timing.Windows[0].Action = 0 }},
		{"negative margin", "before its cutoff", func(p *Profile) { p.Timing.Windows[0].SafetyMargin = -1 }},
		{"unbounded fast head", "chain timing", func(p *Profile) { p.Timing.MinBlockInterval = 0 }},
		{"inverted head envelope", "chain timing", func(p *Profile) { p.Timing.MaxBlockInterval = time.Nanosecond }},
		{"no block count", "block lookup", func(p *Profile) { p.Seed.DrawBlockBudget = 0 }},
		{"one past last block", "block lookup", func(p *Profile) { p.Seed.DrawBlockBudget = 257 }},
		{"last readable block", "", func(p *Profile) { p.Seed.DrawBlockBudget = 256 }},
		{"no seed proof source", "block lookup", func(p *Profile) { p.Seed.Source = "" }},
		{"no seed delay", "block lookup", func(p *Profile) { p.Seed.DelayBlocks = 0 }},
		{"overflow delay", "duration capacity", func(p *Profile) { p.Seed.DelayBlocks = math.MaxUint64 }},
		{"overflow lookup", "duration capacity", func(p *Profile) { p.Seed.LookupBlocks = math.MaxUint64 }},
		{"deadline at 10+20+40", "deadline and elapsed", func(p *Profile) { p.Seed.Deadline = 70 * time.Second }},
		{"deadline one tick later", "", func(p *Profile) { p.Seed.Deadline = 70*time.Second + time.Nanosecond }},
		{"all 256 hashes exhausted before action", "deadline and elapsed", func(p *Profile) { p.Timing.MinBlockInterval = 200 * time.Millisecond }},
		{"27 hours before reconciliation", "proof must outlast", func(p *Profile) { p.Seed.ProofRetention = 27 * time.Hour }},
		{"exact reconciliation cutoff", "proof must outlast", func(p *Profile) { p.Seed.ProofRetention = 27*time.Hour + 30*time.Second }},
		{"claim equals finality", "each outlast finality", func(p *Profile) { p.Seed.ClaimWindow = p.Timing.FinalityBound }},
		{"commit equals finality", "each outlast finality", func(p *Profile) { p.Seed.CommitWindow = p.Timing.FinalityBound }},
		{"reveal equals finality", "each outlast finality", func(p *Profile) { p.Seed.RevealWindow = p.Timing.FinalityBound }},
		{"appeal equals finality", "each outlast finality", func(p *Profile) { p.Seed.AppealWindow = p.Timing.FinalityBound }},
		{"no reconciliation margin", "proof must outlast", func(p *Profile) { p.Seed.Reconcile = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := explicitProfile()
			tc.change(&profile)
			if tc.failure == "" {
				require.NoError(t, profile.Validate())
			} else {
				require.ErrorContains(t, profile.Validate(), tc.failure)
			}
		})
	}
}

func TestProfileChecksRoundingAboveTheMinimumNet(t *testing.T) {
	profile := explicitProfile()
	// At 20 these shares pay 15/3/2. At 22 they pay 16/3/3, so evidence at the floor alone is insufficient.
	profile.Economics.RankBPS[2] = []uint16{7000, 1600, 1400}
	require.ErrorContains(t, profile.Validate(), "positive, distinct")

	// The first two weights are only 10 basis points apart, but the first rank's remainder covers the
	// whole finite range before their independent floors are guaranteed to differ.
	profile.Economics.RankBPS[2] = []uint16{3510, 3500, 2990}
	require.NoError(t, profile.Validate())
}

func TestProfileIntegerTermsAndAssetValidation(t *testing.T) {
	for _, tc := range []struct {
		name, failure string
		change        func(*Profile)
	}{
		{"whitespace in gas identity", "gas asset", func(p *Profile) { p.GasAsset.ID = " token" }},
		{"invalid precision", "payment asset", func(p *Profile) { p.PaymentAsset.Decimals = 78 }},
		{"conflicting metadata", "conflicting metadata", func(p *Profile) { p.PaymentAsset.Symbol = "ALT" }},
		{"uint256 width exceeded", "amount width", func(p *Profile) { p.Economics.MaxBits = 257 }},
		{"invalid commission", "amount width", func(p *Profile) { p.Economics.CommissionBPS = 10000 }},
		{"missing fee rate", "amount width", func(p *Profile) { p.Economics.JurorFeeBPS = 0 }},
		{"positive gross required", "minimum gross", func(p *Profile) { p.Economics.MinimumGross = "0" }},
		{"noncanonical storage", "minimum net", func(p *Profile) { p.Economics.MinimumNet = "020" }},
		{"sub-base-unit fee", "minimum juror fee", func(p *Profile) { p.Economics.MinimumFee = "0.001" }},
		{"32 at 50 percent", "worst-case commission", func(p *Profile) { p.Economics.CommissionBPS = 5000 }},
		{"31 at 35 percent", "worst-case commission", func(p *Profile) { p.Economics.MinimumGross = "31" }},
		{"carry between two partitions", "worst-case commission", func(p *Profile) { p.Economics.MinimumNet = "21" }},
		{"bonded amount below fee", "cover the juror fee", func(p *Profile) { p.Economics.MinimumBondedGross = "1999999999999999999" }},
		{"bond cannot cover fee", "cover the juror fee", func(p *Profile) { p.Economics.MinimumJurorBond = "99999999999999999" }},
		{"fee too wide", "minimum juror fee", func(p *Profile) {
			p.Economics.MinimumFee = "115792089237316195423570985008687907853269984665640564039457584007913129639936"
		}},
		{"rank missing", "rank weights", func(p *Profile) { p.Economics.RankBPS[2] = []uint16{5000, 5000} }},
		{"inverted rank", "strictly descend", func(p *Profile) { p.Economics.RankBPS[1] = []uint16{4500, 5500} }},
		{"split leaves a share unassigned", "sum to 10000", func(p *Profile) { p.Economics.RankBPS[1] = []uint16{5500, 4400} }},
		{"rank rounds to zero", "positive, distinct", func(p *Profile) { p.Economics.RankBPS[2] = []uint16{9950, 30, 20} }},
		{"two ranks round to the same payment", "positive, distinct", func(p *Profile) { p.Economics.RankBPS[2] = []uint16{7800, 1150, 1050} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := explicitProfile()
			tc.change(&profile)
			require.ErrorContains(t, profile.Validate(), tc.failure)
		})
	}
}
