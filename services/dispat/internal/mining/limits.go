// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"math/big"

	"github.com/yohimik/dispat/pkg/models"
)

// MaxShards is the execution bound applied when reading the policy.
const MaxShards = maxShards

// ValidateLimits applies the admission defaults without contacting Git or
// Sonic. A configuration that cannot accommodate one task fails at load time.
func ValidateLimits(cfg *models.MinerConfig) error {
	if _, _, err := capacity(cfg); err != nil {
		return err
	}
	if cfg.Economics != nil {
		_, err := minimumClientScore(*cfg.Economics, new(big.Int))
		return err
	}
	return nil
}
