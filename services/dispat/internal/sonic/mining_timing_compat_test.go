// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import "github.com/yohimik/dispat/services/dispat/internal/chainprofile"

const initialRangeBlocks = chainprofile.LegacyDiscoveryLookbackBlocks

var scanConfirmationBlocks = legacyMiningTiming.ScanConfirmations
