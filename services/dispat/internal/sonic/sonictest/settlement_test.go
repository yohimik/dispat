//go:build !tinygo

package sonictest

import (
	"context"
	"crypto/ecdsa"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

const (
	settlementGas         = 100000
	settlementWait        = 10 * time.Second
	settlementQuietPeriod = 200 * time.Millisecond
)

var (
	settlementJob    = common.HexToHash("0x5e771e")
	settlementDigest = common.HexToHash("0xd1")
	// settlementSecondMiner disclosed the same digest and never settles.
	settlementSecondMiner = common.HexToAddress("0x5e2")
)

// settlementChain is a disclosed job of two miners that anyone may settle, and the keys of two settlers.
type settlementChain struct {
	t              *testing.T
	n              *Node
	eth            *ethService
	client, miner  *ecdsa.PrivateKey
	clientAddress  common.Address
	minerAddress   common.Address
	acceptCallData []byte
}

func newSettlementChain(t *testing.T) *settlementChain {
	client, err := crypto.GenerateKey()
	require.NoError(t, err)
	miner, err := crypto.GenerateKey()
	require.NoError(t, err)
	h := &settlementChain{t: t, n: New(), client: client, miner: miner, clientAddress: crypto.PubkeyToAddress(client.PublicKey),
		minerAddress: crypto.PubkeyToAddress(miner.PublicKey)}
	h.eth = &ethService{h.n}
	h.n.AddJob(JobOptions{ID: settlementJob, Client: h.clientAddress, Miners: []common.Address{h.minerAddress, settlementSecondMiner}, Reward: (*hexutil.Big)(Wei(2)),
		Status: StatusOpen, Result: settlementDigest})
	h.acceptCallData, err = h.n.contract[MarketAddress].Pack("accept", [32]byte(settlementJob), [32]byte(settlementDigest))
	require.NoError(t, err)
	return h
}

// sendAccept signs the accept of the job with the key at its next nonce and submits it.
func (h *settlementChain) sendAccept(key *ecdsa.PrivateKey) (common.Hash, error) {
	nonce := h.eth.GetTransactionCount(crypto.PubkeyToAddress(key.PublicKey), latestBlockTag)
	tx, err := types.SignNewTx(key, types.LatestSignerForChainID(big.NewInt(ChainID)), &types.DynamicFeeTx{ChainID: big.NewInt(ChainID),
		Nonce: uint64(nonce), To: &MarketAddress, Gas: settlementGas, GasFeeCap: big.NewInt(gasPriceWei), Data: h.acceptCallData})
	require.NoError(h.t, err)
	raw, err := tx.MarshalBinary()
	require.NoError(h.t, err)
	return h.eth.SendRawTransaction(raw)
}

func (h *settlementChain) estimateAccept(ctx context.Context, from common.Address) error {
	_, err := h.eth.EstimateGas(ctx, callArgs{From: &from, To: &MarketAddress, Data: h.acceptCallData}, nil)
	return err
}

// TestTwoAcceptsReleasedTogetherLandInOneBlockAndTheSecondRevertsLikeTheContract pins the build-2 race: both
// settlers sent accept while the job was open, one block holds both, and DispatMarketplace.requireOpen reverts the
// second with InvalidJob, in the order the release names the senders.
func TestTwoAcceptsReleasedTogetherLandInOneBlockAndTheSecondRevertsLikeTheContract(t *testing.T) {
	h := newSettlementChain(t)
	h.n.HoldTransactions("market.accept", h.clientAddress)
	h.n.HoldTransactions("market.accept", h.minerAddress)
	clientHash, err := h.sendAccept(h.client)
	require.NoError(t, err)
	minerHash, err := h.sendAccept(h.miner)
	require.NoError(t, err)
	require.Len(t, h.n.Held(), 2)
	require.Nil(t, h.eth.GetTransactionReceipt(clientHash), "a held transaction has no receipt")
	require.NotNil(t, h.eth.GetTransactionByHash(clientHash), "but its hash is known, as a mempool's")
	require.Equal(t, StatusOpen, h.n.Job(settlementJob).Status)
	mined := h.n.Release([]common.Address{h.minerAddress, h.clientAddress})
	require.Len(t, mined, 2)
	require.Equal(t, minerHash, mined[0].Hash, "the release lands the senders in the order it names them")
	require.False(t, mined[0].IsReverted)
	require.True(t, mined[1].IsReverted)
	require.Equal(t, invalidJob, mined[1].Reason)
	require.Equal(t, mined[0].Block, mined[1].Block, "both land in one block")
	require.Equal(t, []common.Hash{settlementJob}, mined[1].Jobs)
	require.Equal(t, types.ReceiptStatusFailed, h.eth.GetTransactionReceipt(clientHash).Status)
	require.Equal(t, mined, h.n.Transactions())
	require.Empty(t, h.n.Held())
	require.Equal(t, StatusChallengeable, h.n.Job(settlementJob).Status, "the bonded job is held once")
}

// TestAHeldEstimateReadsTheChainAsItIsWhenReleased pins the gate before signing: a sender stalled at its estimate
// sees the settlement another sender made meanwhile and is refused, so it signs nothing.
func TestAHeldEstimateReadsTheChainAsItIsWhenReleased(t *testing.T) {
	h := newSettlementChain(t)
	h.n.HoldEstimates("market.accept", h.clientAddress)
	estimated := make(chan error, 1)
	go func() { estimated <- h.estimateAccept(context.Background(), h.clientAddress) }()
	require.Eventually(t, func() bool { return len(h.n.Held()) == 1 }, settlementWait, time.Millisecond)
	require.True(t, h.n.Held()[0].IsEstimate)
	require.NoError(t, h.estimateAccept(context.Background(), h.minerAddress), "another sender is not held")
	_, err := h.sendAccept(h.miner)
	require.NoError(t, err)
	select {
	case <-estimated:
		t.Fatal("the held estimate answered before its release")
	case <-time.After(settlementQuietPeriod):
	}
	require.Empty(t, h.n.Release([]common.Address{h.clientAddress}), "a released estimate lands no transaction")
	require.ErrorContains(t, <-estimated, invalidJob)
	require.Len(t, h.n.Transactions(), 1)

	h.n.HoldEstimates("market.accept", h.clientAddress)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { estimated <- h.estimateAccept(ctx, h.clientAddress) }()
	require.Eventually(t, func() bool { return len(h.n.Held()) == 1 }, settlementWait, time.Millisecond)
	cancel()
	require.ErrorIs(t, <-estimated, context.Canceled, "a sender that went away stops waiting")
	require.Empty(t, h.n.Held())
}

// TestABrokenSettlementLeavesTheJobOpen pins the genuine failures: a rejected transaction is never mined and uses
// no nonce; a reverted one is mined and changes nothing; the next one settles.
func TestABrokenSettlementLeavesTheJobOpen(t *testing.T) {
	h := newSettlementChain(t)
	h.n.RejectNext("market.accept", h.clientAddress)
	_, err := h.sendAccept(h.client)
	require.ErrorContains(t, err, InsufficientFundsMessage)
	require.Empty(t, h.n.Transactions())
	require.Zero(t, h.eth.GetTransactionCount(h.clientAddress, latestBlockTag))
	h.n.RevertNext("market.accept", h.clientAddress)
	_, err = h.sendAccept(h.client)
	require.NoError(t, err)
	require.Len(t, h.n.Transactions(), 1)
	require.True(t, h.n.Transactions()[0].IsReverted)
	require.Equal(t, outOfGasReason, h.n.Transactions()[0].Reason)
	require.Equal(t, StatusOpen, h.n.Job(settlementJob).Status, "a genuine failure leaves the job open")
	_, err = h.sendAccept(h.client)
	require.NoError(t, err)
	require.False(t, h.n.Transactions()[1].IsReverted)
	require.Equal(t, StatusChallengeable, h.n.Job(settlementJob).Status)
}

// TestAJobSettledWithAnotherDigestRevertsEveryLaterAccept pins SettleAs: the job is accepted with the other
// digest and an accept of the disclosed one reverts.
func TestAJobSettledWithAnotherDigestRevertsEveryLaterAccept(t *testing.T) {
	h := newSettlementChain(t)
	other := common.HexToHash("0xd2")
	h.n.SettleAs(settlementJob, other)
	_, err := h.sendAccept(h.miner)
	require.NoError(t, err)
	require.True(t, h.n.Transactions()[0].IsReverted)
	job := h.n.Job(settlementJob)
	require.Equal(t, StatusAccepted, job.Status)
	require.Equal(t, [32]byte(other), job.Result)
}

// TestABehindClockStampsBlocksInThePastAndLogQueriesAreCounted pins SetClockBehind and LogQueries: blocks mined
// after the call carry timestamps the seconds behind the wall clock, and every eth_getLogs is counted.
func TestABehindClockStampsBlocksInThePastAndLogQueriesAreCounted(t *testing.T) {
	const behindSeconds = 60
	h := newSettlementChain(t)
	h.n.SetClockBehind(behindSeconds)
	h.n.Mine(1)
	header, err := h.eth.GetBlockByNumber(latestBlockTag, false)
	require.NoError(t, err)
	require.LessOrEqual(t, header.Time, uint64(time.Now().Unix())-behindSeconds)
	require.Zero(t, h.n.LogQueries())
	_, err = h.eth.GetLogs(filterArgs{})
	require.NoError(t, err)
	require.Equal(t, 1, h.n.LogQueries())
}
