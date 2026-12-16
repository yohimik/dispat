// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "github.com/yohimik/dispat/pkg/models"

// DistributionMode is a run's signed distribution mode. It is typed over the
// published configuration values, so every package reads the names from one
// source without adding to the published API.
type DistributionMode models.DistributionMode

const (
	DistributionCompilation    = DistributionMode(models.DistributionModeCompilation)
	DistributionInterpretation = DistributionMode(models.DistributionModeInterpretation)
	DistributionHybrid         = DistributionMode(models.DistributionModeHybrid)
)

// IsValid answers whether this binary implements the mode. A mode it does
// not implement is refused before effects, never run as another (§28.1).
func (m DistributionMode) IsValid() bool {
	switch m {
	case DistributionCompilation, DistributionInterpretation, DistributionHybrid:
		return true
	default:
		return false
	}
}
