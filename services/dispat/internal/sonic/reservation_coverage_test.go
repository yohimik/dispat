//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPoolAdmissionUsesBothLimitsWithoutAliasingBalances(t *testing.T) {
	const (
		limit     = 13
		available = 17
		reserved  = 10
		needed    = 3
		extra     = 1
		exhausted = "ShallowPool"
	)
	p := PoolCapacity{FrozenWei: big.NewInt(limit), BondedWei: big.NewInt(available), ReservedWei: big.NewInt(reserved), NeedWei: big.NewInt(needed)}
	for range 2 {
		require.NoError(t, p.Check())
		backing := p.BackingWei()
		require.Equal(t, big.NewInt(limit), backing)
		backing.Add(backing, big.NewInt(extra))
		require.Equal(t, big.NewInt(limit), p.BackingWei())
		p.NeedWei.Add(p.NeedWei, big.NewInt(extra))
		require.ErrorContains(t, p.Check(), exhausted)
		p.NeedWei.SetInt64(needed)
		p.FrozenWei, p.BondedWei = p.BondedWei, p.FrozenWei
	}
}
