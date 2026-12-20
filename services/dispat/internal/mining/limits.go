// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"math/big"
	"time"

	"github.com/yohimik/dispat/pkg/models"
)

// The marketplace contract refuses longer jobs: MAXIMUM_TIMEOUT_SECONDS and MAXIMUM_LIFETIME_SECONDS.
const (
	maximumJobTimeout  = 24 * time.Hour
	maximumJobLifetime = 7 * 24 * time.Hour
	jobBoundsError     = "Sonic job timeout must be at most one day and its expiry at most seven days ahead"
)

// Job states as the Sonic marketplace reports them.
const (
	jobStatusOpen      = "open"
	jobStatusAccepted  = "accepted"
	jobStatusCancelled = "cancelled"
	jobStatusExpired   = "expired"
	// A bonded job waits for its challenge window, then for its jury when challenged.
	jobStatusChallengeable = "challengeable"
	jobStatusDisputed      = "disputed"
	// A bonded job a committed miner left silent: sponsors refunded, the disclosers' pay held for the window.
	jobStatusSilenced = "silenced"
)

// MaxShards is the execution bound applied when reading the policy.
const MaxShards = maxShards

// ValidateLimits applies the admission defaults without contacting Git or
// Sonic. A configuration that cannot accommodate one task fails at load time.
func ValidateLimits(cfg *models.MinerConfig) error {
	if _, _, err := capacity(cfg); err != nil {
		return err
	}
	if _, err := parseBondedCaps(cfg.Economics); err != nil {
		return err
	}
	if cfg.Economics != nil {
		_, err := minimumClientScore(*cfg.Economics, new(big.Int))
		return err
	}
	return nil
}
