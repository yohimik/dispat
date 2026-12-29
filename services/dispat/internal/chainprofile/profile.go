// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

// Package chainprofile validates network and deployment terms independently of RPC and credential routing.
package chainprofile

import (
	"fmt"
	"strings"
	"time"
)

const Sonic = "sonic"

type Asset struct {
	// ID is scoped to the network. The backend authenticates the identity, for example a native currency or token address.
	ID       string
	Symbol   string
	Decimals uint8
}

type Timing struct {
	PollInterval, DutyInterval, BondedPollInterval time.Duration
	ReceiptPollInterval                            time.Duration
	DutyLookbackBlocks, DiscoveryLookbackBlocks    uint64
	// MinBlockInterval and MaxBlockInterval bound a healthy head for the timing proof.
	MinBlockInterval, MaxBlockInterval time.Duration
	// ScanConfirmations is the journal replay depth, separate from finality evidence.
	ScanConfirmations uint64
	// FinalityBound is the observation budget for actions that require confirmed predecessor state.
	FinalityBound time.Duration
	Windows       []Window
}

type Window struct {
	Name         string
	Duration     time.Duration
	Observation  time.Duration
	Action       time.Duration
	SafetyMargin time.Duration
}

type Seed struct {
	Source                     string
	DelayBlocks, LookupBlocks  uint64
	DrawBlockBudget            uint64
	DrawActionBudget           time.Duration
	Deadline                   time.Duration
	ClaimWindow, CommitWindow  time.Duration
	RevealWindow, AppealWindow time.Duration
	Reconcile, ProofRetention  time.Duration
}

type Economics struct {
	CommissionBPS, JurorFeeBPS uint16
	// Floors are canonical, unsigned integer strings in the verified payment asset's smallest units.
	MinimumGross, MinimumNet, MinimumBondedGross, MinimumJurorBond, MinimumFee string
	RankBPS                                                                    [3][]uint16
	MaxBits                                                                    uint16
}

type Profile struct {
	GasAsset, PaymentAsset Asset
	Timing                 Timing
	Seed                   Seed
	Economics              Economics
	JobTiming              JobTiming
}

// LegacySonic supplies the existing native Sonic display units, economics and client cadence. A user's old
// chain selection is not evidence of a particular genesis, finality bound or authenticated deployment.
func LegacySonic() Profile {
	return Profile{
		GasAsset:     Asset{ID: "native", Symbol: "S", Decimals: 18},
		PaymentAsset: Asset{ID: "native", Symbol: "S", Decimals: 18},
		Timing: Timing{
			PollInterval: 2 * time.Second, DutyInterval: 30 * time.Second, BondedPollInterval: 30 * time.Second,
			ReceiptPollInterval: time.Second, ScanConfirmations: 64,
			DutyLookbackBlocks: 4096, DiscoveryLookbackBlocks: LegacyDiscoveryLookbackBlocks,
		},
		Seed: Seed{
			Source: "blockhash", DelayBlocks: 5, LookupBlocks: 256, Deadline: 24 * time.Hour,
			ClaimWindow: time.Hour, CommitWindow: 25 * time.Hour, RevealWindow: time.Hour, AppealWindow: 24 * time.Hour,
		},
		JobTiming: legacyJobTiming(),
		Economics: Economics{
			CommissionBPS: 3500, JurorFeeBPS: 500,
			MinimumGross: "32", MinimumNet: "20", MinimumBondedGross: "2000000000000000000",
			MinimumJurorBond: "1100000000000000000", MinimumFee: "100000000000000000",
			RankBPS: [3][]uint16{{10000}, {5500, 4500}, {4000, 3500, 2500}}, MaxBits: 256,
		},
	}
}

// Validate checks an explicit profile. Runtime must still authenticate the network and deployment independently.
func (p Profile) Validate() error {
	if err := p.GasAsset.validate(); err != nil {
		return fmt.Errorf("gas asset: %w", err)
	}
	if err := p.PaymentAsset.validate(); err != nil {
		return fmt.Errorf("payment asset: %w", err)
	}
	if p.GasAsset.ID == p.PaymentAsset.ID && p.GasAsset != p.PaymentAsset {
		return fmt.Errorf("one asset ID has conflicting metadata")
	}
	if err := p.Timing.validate(); err != nil {
		return err
	}
	if err := p.Seed.validate(p.Timing); err != nil {
		return err
	}
	return p.Economics.validate(p.PaymentAsset)
}

func (a Asset) validate() error {
	if !identifier(a.ID) || !identifier(a.Symbol) || a.Decimals > 77 {
		return fmt.Errorf("asset needs a canonical ID and symbol and at most 77 decimal places")
	}
	return nil
}

// identifier checks that a backend-supplied identifier can be stored without whitespace or control characters.
func identifier(value string) bool {
	return value != "" && strings.IndexFunc(value, func(r rune) bool { return r < '!' || r > '~' }) < 0
}

func (t Timing) validate() error {
	if t.MinBlockInterval <= 0 || t.MaxBlockInterval < t.MinBlockInterval ||
		t.PollInterval <= 0 || t.DutyInterval <= 0 || t.BondedPollInterval <= 0 || t.ReceiptPollInterval < 0 ||
		t.ScanConfirmations == 0 || t.FinalityBound <= 0 {
		return fmt.Errorf("invalid chain timing, confirmation depth or finality bound")
	}
	if len(t.Windows) == 0 {
		return fmt.Errorf("profile needs authority-bearing windows")
	}
	seen := make(map[string]bool, len(t.Windows))
	for _, window := range t.Windows {
		if !identifier(window.Name) || seen[window.Name] {
			return fmt.Errorf("invalid or duplicate window %q", window.Name)
		}
		seen[window.Name] = true
		if window.Observation < t.FinalityBound || window.Action <= 0 ||
			!fitsBefore(window.Duration, window.Observation, window.Action, window.SafetyMargin) {
			return fmt.Errorf("window %q must fit observation, action and safety before its cutoff", window.Name)
		}
	}
	return nil
}

// fitsBefore checks an exclusive cutoff without overflowing a sum of duration terms.
func fitsBefore(limit time.Duration, costs ...time.Duration) bool {
	for _, cost := range costs {
		if cost < 0 || cost >= limit {
			return false
		}
		limit -= cost
	}
	return true
}

func (s Seed) validate(t Timing) error {
	if !identifier(s.Source) || s.DelayBlocks == 0 || s.DrawBlockBudget == 0 ||
		s.DrawBlockBudget > s.LookupBlocks || s.DrawActionBudget <= 0 {
		return fmt.Errorf("seed draw exceeds block lookup capacity or has no source or action budget")
	}
	// The slowest head bounds when the seed appears. The fastest healthy head bounds its lookup lifetime.
	seedDelay, delayOk := blockSpan(s.DelayBlocks, t.MaxBlockInterval)
	lookupTime, lookupOk := blockSpan(s.LookupBlocks, t.MinBlockInterval)
	if !delayOk || !lookupOk {
		return fmt.Errorf("seed time envelope exceeds duration capacity")
	}
	if !fitsBefore(s.Deadline, seedDelay, t.FinalityBound, s.DrawActionBudget) ||
		!fitsBefore(lookupTime, t.FinalityBound, s.DrawActionBudget) {
		return fmt.Errorf("seed draw must fit both its deadline and elapsed lookup capacity")
	}
	if s.ClaimWindow <= t.FinalityBound || s.CommitWindow <= t.FinalityBound ||
		s.RevealWindow <= t.FinalityBound || s.AppealWindow <= t.FinalityBound {
		return fmt.Errorf("seed claim, commit, reveal and appeal windows must each outlast finality")
	}
	if s.Reconcile <= 0 ||
		!fitsBefore(s.ProofRetention, s.ClaimWindow, s.CommitWindow, s.RevealWindow, s.Reconcile) {
		return fmt.Errorf("authenticated seed proof must outlast claim, commit, reveal and reconciliation")
	}
	return nil
}

func blockSpan(blocks uint64, interval time.Duration) (time.Duration, bool) {
	const maxDuration = 1<<63 - 1
	if blocks > uint64(maxDuration/interval) {
		return 0, false
	}
	return time.Duration(blocks) * interval, true
}
