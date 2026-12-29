//go:build !tinygo

package sonic

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestBondedV1OptionalMarketplaceCapability(t *testing.T) {
	_, legacy := any(MarketplaceFactory{}).(marketplace.BondedV1Factoryx)
	require.False(t, legacy)

	want, reader := newBondedDeploymentFixtureV1(t)
	client := &Client{chainID: want.chainID, market: want.marketplace.address}
	registry := BondedV1Registry{bondedV1RegistryTestRecord(want)}
	deployment := marketplace.DeploymentRef{
		Network: marketplace.NetworkRef{Backend: "sonic", Token: client.chainID.String()},
		Token:   client.market.Hex(),
	}
	config := bondedV1Factory{
		client: client, registry: registry, deployment: deployment,
		backend: bondedV1RegistryTestBackend{reader},
	}
	var factory marketplace.Factoryx = config
	bonded, ok := factory.(marketplace.BondedV1Factoryx)
	require.True(t, ok)

	_, err := bonded.ConnectBondedV1(t.Context(), marketplace.DeploymentRef{})
	require.ErrorIs(t, err, errBondedV1Selection)
	require.Zero(t, reader.checkpointRead)

	capability, err := bonded.ConnectBondedV1(t.Context(), deployment)
	require.NoError(t, err)
	require.Positive(t, reader.checkpointRead)
	before := reader.checkpointRead
	terms, err := capability.CommissionTerms(t.Context())
	require.NoError(t, err)
	require.Greater(t, reader.checkpointRead, before)
	require.Equal(t, marketplace.CommissionPercentOfTotal, terms.Kind)
	require.Equal(t, want.terms.commissionValue, terms.Value)
	terms.Value.SetUint64(0)
	reread, err := capability.CommissionTerms(t.Context())
	require.NoError(t, err)
	require.Equal(t, want.terms.commissionValue, reread.Value)

	registry[0].CommissionValue.Add(registry[0].CommissionValue, big.NewInt(1))
	mismatch, err := bonded.ConnectBondedV1(t.Context(), deployment)
	require.Error(t, err)
	require.True(t, mismatch == nil, "a refused checkpoint must return no capability")
}

func TestBondedV1CommissionTermsPreserveKind(t *testing.T) {
	for kind, expected := range []marketplace.CommissionKind{
		marketplace.CommissionPercentOfTotal, marketplace.CommissionExtraRelative, marketplace.CommissionExtraAbsolute,
	} {
		value := big.NewInt(149)
		terms, err := bondedV1CommissionTerms(uint8(kind), value)
		require.NoError(t, err)
		require.Equal(t, marketplace.CommissionTerms{Kind: expected, Value: big.NewInt(149)}, terms)
		value.SetUint64(0)
		require.Equal(t, big.NewInt(149), terms.Value)
	}
	for _, bad := range []struct {
		kind  uint8
		value *big.Int
	}{
		{3, big.NewInt(1)}, {0, big.NewInt(-1)}, {0, big.NewInt(10001)},
		{1, new(big.Int)}, {1, big.NewInt(100001)},
		{2, nil}, {2, new(big.Int)}, {2, new(big.Int).Lsh(big.NewInt(1), 128)},
	} {
		terms, err := bondedV1CommissionTerms(bad.kind, bad.value)
		require.Error(t, err)
		require.Zero(t, terms)
	}
}
