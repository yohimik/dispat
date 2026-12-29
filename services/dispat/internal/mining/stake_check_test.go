//go:build !tinygo && !windows

package mining

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/stretchr/testify/require"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// TestAMinerClaimsAndCommitsOnlyWhatItsFreeStakeCanLock pins the two stake checks that keep a miner from doing
// paid work the contract would refuse to lock: before the claim at the best rank's lock, before the commitment at
// the rank it would take, and both fail on an unread stake rather than pass.
func TestAMinerClaimsAndCommitsOnlyWhatItsFreeStakeCanLock(t *testing.T) {
	f := newBondedFake(t)
	ctx := t.Context()
	desk, address := f.minerDesk("MINER")
	market := desk.market
	id := common.HexToHash("0x57a")
	f.node.OpenJob(sonictest.JobOptions{ID: id, Client: common.HexToAddress("0xc1"), Reward: (*hexutil.Big)(sonictest.Wei(2))})
	ref := marketapi.JobRef{Deployment: market.client.Deployment(), Token: id.Hex()}
	bestStake, err := market.client.RequiredStake(ctx, ref, 0)
	require.NoError(t, err)
	secondStake, err := market.client.RequiredStake(ctx, ref, 1)
	require.NoError(t, err)
	best, _ := new(big.Int).SetString(bestStake.BaseUnits(), 10)
	second, _ := new(big.Int).SetString(secondStake.BaseUnits(), 10)
	require.Positive(t, best.Cmp(second), "the first rank locks the most")
	f.node.Deposit(address, second)
	require.EqualError(t, market.checkStake(ctx, id.Hex()), fmt.Sprintf(insufficientStakeFormat, sonic.FormatAmount(best), sonic.FormatAmount(second)))
	require.EqualError(t, market.checkCommitStake(ctx, id.Hex()), fmt.Sprintf(insufficientStakeFormat, sonic.FormatAmount(best), sonic.FormatAmount(second)), "nobody committed: the commitment takes the first rank")
	first := common.HexToAddress("0x01")
	f.node.Deposit(first, sonictest.Wei(100))
	require.NoError(t, f.node.Join(id, first, common.HexToHash("0xd1")))
	require.NoError(t, market.checkCommitStake(ctx, id.Hex()), "the second rank's lock fits")
	joined := len(f.node.Methods())
	f.node.Deposit(address, best)
	require.NoError(t, market.checkStake(ctx, id.Hex()))
	f.requireEveryDroppedCallFails("eth_call", func() error { return market.checkStake(ctx, id.Hex()) })
	f.requireEveryDroppedCallFails("eth_call", func() error { return market.checkCommitStake(ctx, id.Hex()) })
	require.Len(t, f.node.Methods(), joined, "a check signs nothing")
}
