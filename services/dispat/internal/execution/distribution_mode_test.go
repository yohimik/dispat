// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

// The engine implements exactly the published mode names; an empty, a
// differently cased or a future name is not a mode this binary runs.
func TestDistributionModeImplementsExactlyThePublishedNames(t *testing.T) {
	for _, mode := range []models.DistributionMode{models.DistributionModeCompilation,
		models.DistributionModeInterpretation, models.DistributionModeHybrid} {
		require.True(t, DistributionMode(mode).IsValid(), mode)
	}
	for _, mode := range []string{"", "Hybrid", "speculation"} {
		require.False(t, DistributionMode(mode).IsValid(), mode)
	}
}
