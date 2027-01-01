// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

type versionedVerifyTestFactory struct {
	marketplace.Factoryx
	calls int
	err   error
}

func (f *versionedVerifyTestFactory) VerifyVersionedDeployment(context.Context) ([]marketplace.DeploymentCheck, error) {
	f.calls++
	return []marketplace.DeploymentCheck{{Name: "synthetic versioned set", IsPassed: true}}, f.err
}

func TestBondedVerifyCommandsRequireInjectedVersionedCapability(t *testing.T) {
	log := zerolog.Nop()
	factory := &versionedVerifyTestFactory{}
	_, supported := any(sonic.MarketplaceFactory{}).(marketplace.VersionedDeploymentVerifierx)
	require.False(t, supported)
	for _, command := range []string{sonicMinerCommand, sonicMarketplaceCommand} {
		t.Run(command, func(t *testing.T) {
			var normal, bad, write sonicInvocation
			normal.args = []string{command, bondedVerifyGroup}
			bad.args = []string{command, bondedVerifyGroup, "v1"}
			write.args = []string{command, bondedStakeGroup, stakeWithdraw}

			before := factory.calls
			require.ErrorContains(t, runBonded(t.Context(), normal, nil, nil, log), missingSonicConfig)
			require.ErrorContains(t, runBondedWithVerifier(t.Context(), bad, nil, nil, log, factory), "usage")
			require.ErrorContains(t, runBondedWithVerifier(t.Context(), write, nil, nil, log, factory), missingSonicConfig)
			require.Equal(t, before, factory.calls)

			require.NoError(t, runBondedWithVerifier(t.Context(), normal, nil, nil, log, factory))
			require.Equal(t, before+1, factory.calls)
			factory.err = errors.New("synthetic set unverified")
			require.ErrorIs(t, runBondedWithVerifier(t.Context(), normal, nil, nil, log, factory), factory.err)
			factory.err = nil
		})
	}
}
