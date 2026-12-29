// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"strconv"

	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
)

var legacyMiningTiming = chainprofile.LegacySonic().MiningTiming()

func (c *Client) miningTiming() chainprofile.MiningTiming {
	if c.timing != (chainprofile.MiningTiming{}) {
		return c.timing
	}
	return legacyMiningTiming
}

func (client *runtimeClient) MiningTiming() chainprofile.MiningTiming {
	return client.Client.miningTiming()
}

// Keep legacy cursor file identities. A profile with a different threshold
// starts its own replay rather than inheriting another depth's persisted tail.
func (c *Client) scanCursorName(address, suffix string) string {
	depth := c.miningTiming().ScanConfirmations
	if depth == legacyMiningTiming.ScanConfirmations {
		return address + suffix
	}
	return address + ".depth-" + strconv.FormatUint(depth, 10) + suffix
}
