// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic_test

import (
	"testing"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func TestMarketplaceWriteRefusalRetainsBothIdentitiesAndSendsNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("AX1_REFUSAL_SIGNER", hexutil.Encode(crypto.FromECDSA(key)))
	node := sonictest.New()
	node.Fund(crypto.PubkeyToAddress(key.PublicKey), sonictest.Wei(5))
	node.Deposit(crypto.PubkeyToAddress(key.PublicKey), sonictest.Wei(4))
	server, err := node.Serve()
	require.NoError(t, err)
	t.Cleanup(server.Close)
	t.Setenv("AX1_REFUSAL_RPC", server.URL)

	runtime, err := (sonic.MarketplaceFactory{}).Connect(t.Context(), marketplace.Connection{
		ChainID: sonictest.ChainID, Marketplace: sonictest.MarketAddress.Hex(),
		RPCEnv: "AX1_REFUSAL_RPC", SignerEnv: "AX1_REFUSAL_SIGNER", GasLimit: "1 S",
	}, zerolog.Nop())
	require.NoError(t, err)
	t.Cleanup(runtime.Close)

	node.Fail("stake.setJurorBond")
	hash, err := runtime.SetJurorBond(t.Context(), sonictest.Wei(2))
	require.Empty(t, hash)
	require.ErrorIs(t, err, sonic.ErrRejectedEstimate)
	require.ErrorContains(t, err, "Sonic transaction rejected during estimation. Check funding and contract state")
	require.Empty(t, node.Methods())
	require.ErrorIs(t, err, marketplace.ErrRejectedEstimate)
}
